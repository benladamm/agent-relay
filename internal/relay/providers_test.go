package relay

import (
	"bytes"
	"testing"
)

func TestAllRelayProvidersRoundTrip(t *testing.T) {
	sampleData := []byte{0x1f, 0x8b, 0x08, 0x00, 0x01, 0x02, 0xfe, 0xff, 'R', 'E', 'L', 'A', 'Y'}
	providers := []struct {
		name string
		fn   func(encrypted []byte, passcode string) (string, error)
	}{
		{name: "temp.sh", fn: uploadTempSh},
		{name: "x0.at", fn: uploadX0At},
		{name: "filebin.net", fn: uploadFilebin},
	}

	for _, p := range providers {
		t.Run(p.name, func(t *testing.T) {
			passcode := GeneratePasscode()
			encrypted, err := EncryptPayload(sampleData, passcode)
			if err != nil {
				t.Fatalf("EncryptPayload failed: %v", err)
			}

			code, err := p.fn(encrypted, passcode)
			if err != nil {
				t.Fatalf("%s upload failed: %v", p.name, err)
			}
			t.Logf("%s share code: %s", p.name, code)

			decrypted, err := DownloadEncryptedBundle(code)
			if err != nil {
				t.Fatalf("%s download failed: %v", p.name, err)
			}

			if !bytes.Equal(sampleData, decrypted) {
				t.Fatalf("%s payload mismatch: got %x, want %x", p.name, decrypted, sampleData)
			}
		})
	}
}
