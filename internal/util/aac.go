package util

// AACChannelCount translates the MPEG-4 channel configuration shared by
// ADTS and AudioSpecificConfig. Configuration 7 denotes 7.1 surround.
func AACChannelCount(config uint8) uint8 {
	if config == 7 {
		return 8
	}
	return config
}
