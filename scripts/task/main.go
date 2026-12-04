// Command task runs lofty-go maintenance tasks:
//
//	go run ./scripts/task check                          # every quality gate from AGENTS.md
//	go run ./scripts/task release vX.Y.Z[-PRERELEASE]    # check, then cut and push a release
//
// check has no side effects and works on a dirty tree.
//
// release flow: preflight (tag format, branch, clean tree, tag unused, in
// sync with the remote) → check → empty release commit → annotated tag →
// atomic push of branch and tag. Pushing the tag triggers
// .github/workflows/release.yml, which publishes the GitHub Release. It stops
// at the first failure and never commits, tags, or pushes before every check
// has passed. A Go library has no version file to bump, so the release
// commit is empty and only marks the release point.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const usage = `usage:
  go run ./scripts/task check
  go run ./scripts/task release vX.Y.Z[-PRERELEASE]`

const (
	remote = "origin"
	branch = "main"
)

// SemVer 2.0 with the mandatory Go "v" prefix; build metadata is not
// allowed in Go module versions.
var tagPattern = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

type check struct {
	name string
	run  func() error
}

func main() {
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 1 && args[0] == "check":
		err = runChecks()
	case len(args) == 2 && args[0] == "release":
		err = release(args[1])
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", args[0], err)
		os.Exit(1)
	}
}

func runChecks() error {
	for _, c := range checks() {
		fmt.Printf("\n==> %s\n", c.name)
		if err := c.run(); err != nil {
			return fmt.Errorf("check %q failed: %w", c.name, err)
		}
	}
	fmt.Println("\nAll checks passed.")
	return nil
}

func release(tag string) error {
	if err := preflight(tag); err != nil {
		return err
	}
	if err := runChecks(); err != nil {
		return err
	}

	fmt.Printf("\n==> release %s\n", tag)
	steps := [][]string{
		{"git", "commit", "--allow-empty", "-m", "chore(release): " + tag},
		{"git", "tag", "-a", tag, "-m", tag},
		// --atomic: the branch and tag land together or not at all.
		{"git", "push", "--atomic", remote, branch, tag},
	}
	for _, s := range steps {
		if err := run(s...); err != nil {
			return err
		}
	}
	fmt.Printf("\nReleased %s; GitHub Actions now publishes the release.\n", tag)
	return nil
}

// preflight rejects every state in which a release commit or tag would be
// wrong, before any slow check runs.
func preflight(tag string) error {
	fmt.Println("==> preflight")
	if !tagPattern.MatchString(tag) {
		return fmt.Errorf("invalid tag %q: want vMAJOR.MINOR.PATCH[-PRERELEASE]", tag)
	}
	if cur, err := output("git", "rev-parse", "--abbrev-ref", "HEAD"); err != nil {
		return err
	} else if cur != branch {
		return fmt.Errorf("on branch %q, releases are cut from %q", cur, branch)
	}
	if status, err := output("git", "status", "--porcelain"); err != nil {
		return err
	} else if status != "" {
		return fmt.Errorf("working tree is not clean:\n%s", status)
	}
	if _, err := output("git", "rev-parse", "--quiet", "--verify", "refs/tags/"+tag); err == nil {
		return fmt.Errorf("tag %s already exists locally", tag)
	}
	if err := run("git", "fetch", "--quiet", remote, branch); err != nil {
		return err
	}
	if remoteTag, err := output("git", "ls-remote", "--tags", remote, "refs/tags/"+tag); err != nil {
		return err
	} else if remoteTag != "" {
		return fmt.Errorf("tag %s already exists on %s", tag, remote)
	}
	// Local may be ahead (those commits ship with the release) but must not
	// be behind or diverged, or the push would be rejected after tagging.
	if err := run("git", "merge-base", "--is-ancestor", remote+"/"+branch, "HEAD"); err != nil {
		return fmt.Errorf("HEAD does not contain %s/%s; pull first", remote, branch)
	}
	return nil
}

// checks mirrors the quality gates documented in AGENTS.md.
func checks() []check {
	test := []string{"go", "test", "-count=1"}
	// The race detector needs cgo; CI always runs -race on the tag anyway.
	if env, _ := output("go", "env", "CGO_ENABLED"); env == "1" {
		test = append(test, "-race")
	}
	test = append(test, "./...")

	return []check{
		{"go mod tidy", cmd("go", "mod", "tidy", "-diff")},
		{"go mod verify", cmd("go", "mod", "verify")},
		{"go build", cmd("go", "build", "./...")},
		{"go vet", cmd("go", "vet", "./...")},
		{"facade drift", facadeDrift},
		{"golangci-lint", cmd(tool("golangci-lint", "github.com/golangci/golangci-lint/v2/cmd/golangci-lint", "run", "./...")...)},
		{"staticcheck", cmd(tool("staticcheck", "honnef.co/go/tools/cmd/staticcheck", "./...")...)},
		{"govulncheck", cmd(tool("govulncheck", "golang.org/x/vuln/cmd/govulncheck", "./...")...)},
		{"gosec", cmd(tool("gosec", "github.com/securego/gosec/v2/cmd/gosec", "-quiet", "./...")...)},
		{"gopls check", goplsCheck},
		{"go test", cmd(test...)},
	}
}

// facadeDrift regenerates the facade and compares it with the current file
// content (not git HEAD), so it also works on a dirty tree. The original is
// always restored: check must not modify the working tree.
func facadeDrift() error {
	const path = "facade_gen.go"
	before, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	defer func() { _ = os.WriteFile(path, before, 0o644) }() // #nosec G306 G703 -- constant path; restores a tracked source file with standard permissions
	if _, err := output("go", "run", "./scripts/facadegen"); err != nil {
		return err
	}
	after, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(before, after) {
		return errors.New("facade_gen.go is stale; regenerate with `go run ./scripts/facadegen`")
	}
	return nil
}

// goplsCheck treats any diagnostic as a failure: gopls check reports
// findings on stdout without a reliable non-zero exit code.
func goplsCheck() error {
	files, err := output("git", "ls-files", "*.go")
	if err != nil {
		return err
	}
	args := append([]string{"check"}, strings.Fields(files)...)
	diags, err := output(tool("gopls", "golang.org/x/tools/gopls", args...)...)
	if diags != "" {
		fmt.Println(diags)
		return errors.New("gopls reported diagnostics")
	}
	return err
}

// tool resolves an installed binary (PATH, then GOBIN/GOPATH/bin) and falls
// back to `go run <pkg>@latest`, matching the AGENTS.md convention. It
// returns the full argv with args appended.
func tool(bin, pkg string, args ...string) []string {
	return append(toolPath(bin, pkg), args...)
}

func toolPath(bin, pkg string) []string {
	if p, err := exec.LookPath(bin); err == nil {
		return []string{p}
	}
	for _, key := range []string{"GOBIN", "GOPATH"} {
		dir, _ := output("go", "env", key)
		if dir == "" {
			continue
		}
		if key == "GOPATH" {
			dir = filepath.Join(filepath.SplitList(dir)[0], "bin")
		}
		if p, err := exec.LookPath(filepath.Join(dir, bin)); err == nil {
			return []string{p}
		}
	}
	return []string{"go", "run", pkg + "@latest"}
}

func cmd(args ...string) func() error {
	return func() error { return run(args...) }
}

// run streams the command's output to the terminal.
func run(args ...string) error {
	c := exec.Command(args[0], args[1:]...) // #nosec G204 G702 -- fixed developer tool invocations; the only user input is the tag, validated by tagPattern before use
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// output captures stdout without trailing newlines (leading spaces are
// significant in `git status --porcelain`); stderr still streams.
func output(args ...string) (string, error) {
	var out bytes.Buffer
	c := exec.Command(args[0], args[1:]...) // #nosec G204 G702 -- fixed developer tool invocations; the only user input is the tag, validated by tagPattern before use
	c.Stdout, c.Stderr = &out, os.Stderr
	err := c.Run()
	if err != nil {
		err = fmt.Errorf("%s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimRight(out.String(), "\r\n"), err
}
