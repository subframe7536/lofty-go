# AGENTS.md — lofty-go

Go port of [lofty-rs](https://github.com/Serial-ATA/lofty-rs) (audio metadata
library). The Rust source lives in `lofty-rs/` (a git submodule pinned to the
upstream commit; run `git submodule update --init` first, it is empty
otherwise) and is the ground truth for semantics. Test fixtures are
**reused** from the Rust tree — never copy them.

## Build, test & tooling

Module: `github.com/subframe7536/lofty-go` (Go 1.25+, pure Go / no cgo; facade codegen via `go run ./scripts/facadegen`).

### Build & test

```bash
go build ./...                          # compile all packages
go test ./...                           # ~15s across all packages (root has no tests)
go test -race ./...                     # race detector (important for GlobalOptions & concurrent reads)
go test -v -run=^TestX$ ./<pkg>         # focused test; anchor regex + -v verifies match
go test -v -run=^TestX$/^Sub$ ./<pkg>   # focused subtest
go test -count=1 -failfast ./<pkg>      # bypass test cache; stop on first failure
go test -coverprofile=/tmp/cover.out ./... && go tool cover -func=/tmp/cover.out
```

### Quality, formatting & modfiles

Tools live in `$(go env GOPATH)/bin` (`GOBIN`). When a third-party tool is missing locally, run it ad-hoc via `go run <pkg>@latest`:

```bash
# Built-in checks & modfile hygiene
go vet ./...                            # `go tool vet help` lists analyzers
go mod tidy -diff                       # verify go.mod/go.sum sync without modifying
go mod verify                           # verify module cache checksums
gofmt -l -s .                           # check formatting when golangci-lint is absent (`-w` to apply)

# Linters & formatters (.golangci.yml: standard + copyloopvar, misspell, perfsprint,
# unconvert, unparam, usestdlibvars; gofumpt + goimports formatting)
golangci-lint run ./...
golangci-lint fmt ./...                 # auto-fix formatting + imports (gofumpt is stricter than gofmt)
staticcheck ./...                       # or `go run honnef.co/go/tools/cmd/staticcheck@latest ./...`
govulncheck ./...                       # or `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`
gopls check **/*.go                     # LSP diagnostics on edited files
```

Deep-audit tools (ad-hoc via `go run`):

- `go run github.com/securego/gosec/v2/cmd/gosec@latest ./...` — security scan. Every finding has been audited: intentional exceptions carry `// #nosec Gxxx -- <reason>` (respected by default; do NOT pass `-nosec`, it _disables_ suppression) — keep gosec at 0 issues.
- `go run golang.org/x/tools/cmd/deadcode@latest -test ./...` — unused-code scan (note: library repo has no app `main()`, so review exported-API hits carefully).

### Check & release

```bash
go run ./scripts/task check                # every gate above + facade drift + tests; no side effects
go run ./scripts/task release v0.2.0       # preflight + check, then empty release commit, annotated tag, atomic push
```

`release` must run on a clean `main` that contains `origin/main`. Pushing the tag
triggers `.github/workflows/release.yml` (CI → GitHub Release → proxy warm-up).

### Docs, modernization & refactoring

```bash
go doc [-src] <pkg>[.<Symbol>]          # fast offline API/source lookup before reading large files
go fix -diff ./...                      # Go 1.26+ modernizer (preview first; disable noisy analyzers via -<name>=false)
gofmt -r '<pat> -> <repl>' .            # AST-safe structural rewrite (omit -w first to preview)
go mod why -m <module>                  # explain why a dependency is in go.mod
```

### Fuzzing, stress & benchmarks

```bash
# Fuzzing (`tests/fuzz_test.go`: FuzzReadFrom, FuzzId3v2Parse)
# Regular `go test` only runs seeds; fuzz targets must run one at a time on `./tests` (not `./...`).
go test -fuzz=^FuzzReadFrom$ -fuzztime=30s ./tests
go test -fuzz=^FuzzId3v2Parse$ -fuzztime=30s ./tests

# Stress flaky tests (`-count` runs serially; `stress` runs test binary in parallel)
go test -run=^TestX$ -count=100 ./<pkg>
go test -c -o=/tmp/pkg.test ./<pkg> && go run golang.org/x/tools/cmd/stress@latest /tmp/pkg.test -test.run=^TestX$

# Benchmarks & profiling (`tests/bench_test.go`)
# Always pass `-o=/tmp/tests.test` when profiling so no `*.test` binary is left in the repo.
go test -run=^$ -bench=. -benchmem ./tests
go test -run=^$ -bench=. -benchmem -count=10 ./tests > /tmp/after.txt
go run golang.org/x/perf/cmd/benchstat@latest /tmp/before.txt /tmp/after.txt
go test -run=^$ -bench=^BenchmarkParseId3v2Tag$ -o=/tmp/tests.test -cpuprofile=/tmp/cpu.out -memprofile=/tmp/mem.out ./tests
go tool pprof -top /tmp/cpu.out
```

## Layout

The repo follows the Go-idiomatic `image`-style layout: a root facade plus
public format packages over internal shared layers. The public API is
unchanged — `lofty.X` resolves through generated aliases.

| Path                                                                       | Rust counterpart                             | Contents                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| -------------------------------------------------------------------------- | -------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `internal/util`                                                            | `util/{alloc,io,text}.rs`, `config/`         | `Option[T]`, Global/Parse/WriteOptions, error types, alloc limits, FileLike/Splice, text codecs, synchsafe/frame-sync helpers                                                                                                                                                                                                                                                                                                                    |
| `internal/meta`                                                            | `tag/`, `file/`, `probe.rs`, `resolve.rs`    | `Tag`/`TagItem`/`ItemKey`, `TaggedFile`, `FileType`, `Probe`, format/tag registries, read/write dispatch, `verifiedFile`. Internal tests are `package meta`; ported facade-level tests of `Tag`/`Picture`/resolvers are `package meta_test` alongside them — they must NOT import `lofty`, `mpeg` or `flac`, because `helpers_test.go` init-registers stub readers/writers for MPEG+FLAC and the real registrations would panic on the duplicate |
| `internal/tagpos`                                                          | —                                            | ID3v1 tail-locator shared by `id3v1`/`lyrics3`/`mpeg` (breaks the id3v1↔lyrics3 cycle)                                                                                                                                                                                                                                                                                                                                                           |
| `internal/testutil`                                                        | —                                            | fixture path resolution + shared test helpers; tests live in the package whose internals they exercise                                                                                                                                                                                                                                                                                                                                           |
| `id3v1`, `id3v2`, `vorbis`, `lyrics3`                                      | `id3/v1`, `id3/v2`, `ogg/tag`, `id3/lyrics3` | tag implementations (`id3v2` is a native port: `tag.go` tag+header, `read.go`/`write.go` frame walk+serialize, `frame.go`/`framelist.go`/`items*.go` typed frames, `convert.go` generic-Tag split/merge)                                                                                                                                                                                                                                         |
| `ape`, `ogg`, `flac`, `mp4`, `iff`, `mpeg`, `dsf`, `wavpack`, `mpc`, `aac` | `<format>/`                                  | file readers/writers; `mp4` includes `Ilst`/`Atom`/`AtomData`                                                                                                                                                                                                                                                                                                                                                                                    |
| root (`package lofty`)                                                     | —                                            | **pure facade**: `facade_gen.go` re-exports every moved public symbol (regenerate with `go run ./scripts/facadegen`); no test files at root                                                                                                                                                                                                                                                                                                      |
| `tests/` (`package lofty_test`)                                            | Rust `tests/`                                | black-box integration tests: file read/write dispatch, TagLib corpus, fuzz/bench. Dot-imports the facade so ported call sites stay unqualified; `shim_util_test.go` holds internal bridges                                                                                                                                                                                                                                                       |
| `*_test.go`                                                                | Rust `tests/` + `src/**/tests.rs`            | ported test cases, distributed to their owning package; format-specific ports are external `<pkg>_test` files dot-importing the facade (e.g. `id3v2/id3v2_header_test.go`)                                                                                                                                                                                                                                                                       |

Dependency rule: `internal/util` ← `internal/meta` ← format packages ← root
facade. Format packages never import the root; they register themselves in
`init()` via `meta.RegisterFormatReader`/`RegisterFormatWriter`/
`RegisterTagDumper`, so `import lofty` activates every format.

## Dependencies (deliberate — reuse over reimplement)

- `github.com/bogem/id3v2/v2` — test-only parse oracle (`bogemFrames` in
  tests); production ID3v2 read/write is the native `id3v2` package

MP4 box traversal, Ogg page read/write, FLAC metadata blocks (`flac/block.go`),
and Latin-1/UTF-16 codecs are all hand-rolled in the `mp4`, `ogg`, and `internal/util` packages.

## Port-parity rules that matter

When porting Rust behavior, mirror these exactly — they were the source of
most debugging:

- **Companion tags.** `Tag` carries an unexported `companionTag` (`any`).
  Split/merge per format: on read, unconvertible frames stay in the
  companion (`PreserveFormatSpecificItems` global option); on write they
  are replayed. Patterns to copy: `vorbisCommentsSplitTag` (vorbis pkg),
  `Ilst.Tag()`/`IlstFromTag` (mp4 pkg), `Id3v2Tag` remainder
  (`id3v2/convert.go`).
- **Merge vs dedup on write** (Rust `from_tag` + `Frame` eq semantics):
  multi-valued keys merge `\0` into one frame; single-valued keys dedup
  by ID first-wins. See `id3v2/convert.go` (`multiTxxxKeys`/
  `langMerge`/`textMerge`/`seenFrame` etc.). POPM dedups by email, UFID by
  owner, TXXX by desc, COMM/USLT by lang+desc.
- **N/T pair frames** (TRCK/TPOS/MVIN): `splitn(2, ['\0','/'])`, trim each,
  both must parse as u32 else the whole frame is retained (`splitNumPair`).
  Write uses `0/total` when only a total exists.
- **Strict vs relaxed**: `ParsingModeStrict/BestAttempt/Relaxed` must
  change failure-vs-skip behavior, not just error wrapping.
- **Trailing NULs / BOM**: strip per-encoding; each `\0`-separated segment
  may carry its own UTF-16 BOM (`utf16DecodeBytes` strips all of them).
- **No trailing text terminator**: Rust doesn't write one after the last
  text value; the native writer matches so round-trips are byte-identical.
- **Latin-1 byte 0xFF**: rejected/replaced exactly like Rust (see
  `latin1Encode` use in lyrics3/ape paths).
- **Empty vendor**: `VorbisCommentsTag` default vendor is `""` (Rust
  `VorbisComments::new()`), not a lofty string. The vendor string is not
  round-tripped through `ItemKeyEncoderSoftware` (upstream issue #788 / PR
  #800).
- **APEv2 flags**: header `0xE0` (IS_HEADER|CONTAINS_FOOTER|CONTAINS_HEADER),
  footer `0xC0`.
- **Sizes**: `Id3v2Header.Size` excludes the 10-byte header and footer but
  includes the extended header. APE `file_length` uses the reader position after
  the trailing tag attempt. MP4 `dfLa` payload contains a 4-byte FLAC block
  header before STREAMINFO.
- **APE remaining size**: Go subtracts `8 + len(key) + valueSize` per item
  loop iteration (actual item size); Rust `ape/tag/read.rs` only subtracts 4
  (`value_size`), which is an upstream oversight that miscounts remaining
  bytes. Go's strict accounting is an intentional deviation for robustness.
- **Ogg page errors are two-tiered** (`oggHeaderError`): header/segment-table
  failures end packet scans (`Packets::read_count`'s `while let Ok`) and are
  the only retry candidates in `find_last_page`; body errors abort. The
  comment packet's vendor is the file's — on write it always overrides the
  tag's own vendor; truncated vendor = hard error,
  invalid UTF-8 → `""`.
- **Vorbis values**: trailing NULs trimmed on read (`utf8_decode_str`),
  including TRACKNUMBER/DISCNUMBER before the `n/total` split. Unknown-key
  items are dropped in generic→concrete conversion (`map_key` → None), not
  stored under their description.

## Intentional deviations from Rust (reviewed; do not "fix")

- **Content sniffing:** `ReadFromPath` falls back to content detection when the
  extension is unknown; Rust returns an error. Likewise `Probe.ReadBound`
  guesses the type when none is set (Rust's `read_bound` errors). Accounts for the differential
  diffs on `empty_vorbis.oga`, `no-tags.3g2`, `id3v2/test.atxt`,
  `id3v2/test.geob`, `id3v2/trailing_nulls.id3v24`.
- **ID3v2 (parsing/conversion):** `verifyFrame` accepts OWNE/ETCO and the
  Go-only SYLT/GEOB/ATXT frames (upstream `verify_frame` has neither);
  COMM/USLT descriptions apply to every NUL-split item; nested CHAP/CTOC depth
  is capped at 8 (`maxFrameNesting`) and decompressed frames are bounded by
  `AllocationLimit`. `Locator` items are written to URL frames.
- **ID3v2 (write defects fixed on purpose; each has a code comment and a
  round-trip test in `id3v2/write_fixes_test.go`).** Upstream writes bytes
  that other readers, and our own, mis-parse; Go deliberately does not match
  them byte for byte:
  - The extended header flag (0x40) is set in the header flags whenever a CRC
    or restrictions extended header is written (v2.3 and v2.4). Upstream never
    sets it, so readers treat the extended header as frame data.
  - v2.3 header flags use the real bits (unsynchronisation 0x80, extended
    header 0x40, experimental 0x20); upstream writes experimental as 0x40 and a
    footer bit (0x10) that v2.3 lacks. v2.3 tags are never written with a
    footer.
  - The tag-level unsynchronisation bit is not written (v2.3 and v2.4) because
    the writer never unsynchronises content; likewise unencrypted frames are written with
    the compression, unsynchronisation and data-length-indicator flags cleared,
    since their content is written plain (upstream keeps the parsed flags, so a
    frame read as compressed is re-written claiming to be compressed).
  - v2.3 tag size counts the whole 14-byte extended header (upstream counts 10).
  - Encrypted frames preserve their opaque payload and compression flag.
    The frame length includes all format fields. v2.3 uses decompressed
    size (only with compression), method symbol, then optional group.
    v2.4 uses optional group, method symbol, then optional synchsafe DLI.
  - The v2.4 CRC covers frames and padding after the extended header.
    Upstream skips padding and the first frame byte when restrictions exist.
  - `Id3v2Header.FullTagSize()` is `Size + 10 (+10 footer)`. Upstream also adds
    `extended_size`, which `Size` already includes, so APE/MPC stream lengths
    for tags with an extended header differ from Rust. New
    `Id3v2Header.ContentSize()` (bytes after the extended header) replaces
    `Size - ExtendedSize` in `ParseId3v2Tag`, AAC and MPEG; for v2.3 it also
    skips the extended header's 4-byte size field, which upstream leaves
    unaccounted. `LocateId3v2` already counts only what is left of the tag
    (upstream reads/skips `size` bytes after the extended header was consumed).
- **Generic saves:** Companion-only tags survive bound saves and count as
  content for read-only checks. WAV, AIFF, DFF and DSF serialize companion
  ID3v2 frames before deciding whether to remove the tag.
- **IFF:** In lenient mode, insert ID3v2 and RIFF INFO before an unreadable
  tail so that readers can still reach the new tag. Replace all matching
  ID3v2 chunks (WAV, AIFF, DFF) and RIFF INFO lists on save because the
  readers merge duplicate chunks.
- **Ogg:** When a packet fills a page exactly, the full page has granule
  position -1. The following zero-length segment finishes the packet.
- **MP4:** UTF-16 atoms are written as real UTF-16BE; `dfLa` reads a fixed
  18-byte STREAMINFO; after a non-strict bad `data` child later children are
  not pre-read.
- **APE:** generic-Tag conversion routes `Cover Art` items through pictures,
  merges same-key text with NUL, merges Track/Disc pairs on write, and outputs
  items, then pairs, then pictures. After a leading APE tag Go keeps scanning
  for the MAC header (Rust effectively errors). On write, a leading APE tag is
  detected and removed (Rust reads the preamble twice, so it never finds it).
- **Ogg:** `SaveFile` with no `VorbisComments` is a no-op. `MulDivRound`
  saturates where Rust truncates `u128 as u64`.
- **FLAC:** Rust's `insert_picture` returns the replaced picture; Go splits it
  into `InsertPicture` (returns only `error`) and `InsertPictureReplacing`
  (also returns the replaced picture).
- **ID3v1 detection:** streams of 128..130 bytes are treated as ID3v1
  (`internal/tagpos/tagpos.go`).
- **APE:** `RespectReadOnly` retains protected items and honors the tag-level flag.
- **AAC:** duration counts 1024 samples per complete ADTS raw data block.
  Audio bitrate excludes tags and overall bitrate includes them. AAC and MPEG
  skip leading ID3v2 tags and their footers when `ReadTags` is false. Both
  merge consecutive tags when reading and replace the full prefix on save.
- **MP4:** `drms` and unknown sample entries are skipped to the end of the
  entry.
- **MPC:** `stream_version` is set correctly; upstream never assigns it, so
  `MpcFile::stream_version()` always reports SV8.
- **DSF:** `DsfFormatId` mirrors upstream's `FormatId` (`DsdRaw = 0`, anything
  else is `Other(u32)`, here `DsfFormatId.Other()`); there are no other named
  constants.

## Fixture paths

- General: `lofty-rs/lofty/tests/files/assets/`
- Tag assets: `lofty-rs/lofty/tests/tags/assets/` (e.g. `id3v2/`, `apev2/`)
- TagLib corpus: `lofty-rs/lofty/tests/taglib/data/`
- ID3v1: `lofty-rs/lofty/tests/tags/id3v1/assets/` (+ `generation.log`)

## Known gaps

ID3v2 is a full native port — `Id3v2Tag`/`FrameList`/`Frame`/`FrameId`/
`FrameFlags`, typed frames, v2.2/v2.3/v2.4 headers, footer/CRC/
restrictions, extended headers, unsynchronisation, v2.3↔v2.4 conversion,
`Id3v2TagFlags`-aware writing (`create_tag`/`create_tag_v3` in
`id3v2/write.go`). MP4 writes update `stco`/`co64`/`tfhd` chunk offsets
(Rust `AtomWriterCompanion::update_offsets` parity). MP4 write does not
currently support promoting 32-bit boxes to 64-bit extended boxes when
metadata crosses 4 GiB; attempting to write boxes >4 GiB returns
`TooMuchDataError`.

## Conventions

- Match Rust names where possible: `Option[T]`, `Some/None`, `IsSome/
  IsNone`, `ok bool` returns, `XxxFromStr` parsers, `TagType*` constants.
- Error types mirror `LoftyError`/`FileParseError`/`TagError` in
  `internal/util/errors.go` and `internal/meta/errors.go`.
- No doc files beyond README/AGENTS unless asked.
- Don't commit `*.test` binaries, profile/coverage outputs, or `dbg_*` files.
