package audio

import "encoding/binary"

// Int16ToFloat32 converts 16-bit PCM to float32 samples in [-1, 1].
func Int16ToFloat32(pcm []byte) []float32 {
	count := len(pcm) / 2
	out := make([]float32, count)
	for i := 0; i < count; i++ {
		sample := int16(binary.LittleEndian.Uint16(pcm[i*2:]))
		out[i] = float32(sample) / 32768.0
	}
	return out
}

// Float32ToInt16 converts float32 samples in [-1, 1] to 16-bit PCM.
func Float32ToInt16(samples []float32) []byte {
	out := make([]byte, len(samples)*2)
	for i, s := range samples {
		// Clamp to [-1, 1]
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		sample := int16(s * 32767)
		binary.LittleEndian.PutUint16(out[i*2:], uint16(sample))
	}
	return out
}

// Resample24kTo16k does naive linear interpolation downsample.
// Input: 24kHz mono float32. Output: 16kHz mono float32.
func Resample24kTo16k(in []float32) []float32 {
	if len(in) == 0 {
		return nil
	}
	ratio := 24000.0 / 16000.0
	outLen := int(float64(len(in)) / ratio)
	out := make([]float32, outLen)
	for i := 0; i < outLen; i++ {
		pos := float64(i) * ratio
		idx := int(pos)
		frac := float32(pos - float64(idx))
		if idx+1 < len(in) {
			out[i] = in[idx]*(1-frac) + in[idx+1]*frac
		} else {
			out[i] = in[idx]
		}
	}
	return out
}

// Resample16kTo24k does naive linear interpolation upsample.
// Input: 16kHz mono float32. Output: 24kHz mono float32.
func Resample16kTo24k(in []float32) []float32 {
	if len(in) == 0 {
		return nil
	}
	ratio := 24000.0 / 16000.0
	outLen := int(float64(len(in)) * ratio)
	out := make([]float32, outLen)
	for i := 0; i < outLen; i++ {
		pos := float64(i) / ratio
		idx := int(pos)
		frac := float32(pos - float64(idx))
		if idx+1 < len(in) {
			out[i] = in[idx]*(1-frac) + in[idx+1]*frac
		} else {
			out[i] = in[idx]
		}
	}
	return out
}
