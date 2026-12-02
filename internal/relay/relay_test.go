package relay_test

import (
	"bytes"
	"testing"

	"github.com/benladamm/agent-relay/internal/relay"
)

func TestRelayUploadDownload(t *testing.T) {
	// Include null bytes and high bytes to catch text/HTML corruption.
	sampleData := []byte{
		0x00, 0x01, 0x02, 0xff, 0xfe, 0x10, 0x20, 0x30,
		'H', 'e', 'l', 'l', 'o', ' ', 'a', 'g', 'e', 'n', 't', '-', 'r', 'e', 'l', 'a', 'y', 0x00, 0x8b, 0x1f,
	}
	passcode := relay.GeneratePasscode()

	t.Logf("Generated passcode: %s", passcode)

	code, err := relay.UploadEncryptedBundle(sampleData, passcode)
	if err != nil {
		t.Fatalf("Upload failed: %v", err)
	}
	t.Logf("Received share code: %s", code)

	decrypted, err := relay.DownloadEncryptedBundle(code)
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}

	if !bytes.Equal(sampleData, decrypted) {
		t.Fatalf("Payload mismatch: got %x, want %x", decrypted, sampleData)
	}

	t.Logf("Success! Decrypted binary payload matches (%d bytes)", len(decrypted))
}
