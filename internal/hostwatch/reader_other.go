//go:build !darwin

package hostwatch

func newPlatformReader() Reader {
	return StubReader{}
}
