package relay

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const relayUserAgent = "agent-relay/1.0"

var relayHTTPClient = &http.Client{Timeout: 10 * time.Minute}

// GeneratePasscode creates a random 6-character alphanumeric passphrase.
func GeneratePasscode() string {
	const chars = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}

func generateRandomBinID() string {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return "ar" + string(b)
}

type uploadProvider struct {
	name string
	fn   func(encrypted []byte, passcode string) (string, error)
}

// UploadEncryptedBundle encrypts bundle data with a passcode and uploads to an ephemeral relay with fallback.
// Returns the sharing code needed to retrieve and decrypt it.
func UploadEncryptedBundle(bundleBytes []byte, passcode string) (string, error) {
	encrypted, err := EncryptPayload(bundleBytes, passcode)
	if err != nil {
		return "", fmt.Errorf("encryption failed: %w", err)
	}

	providers := []uploadProvider{
		{name: "temp.sh", fn: uploadTempSh},
		{name: "x0.at", fn: uploadX0At},
		{name: "filebin.net", fn: uploadFilebin},
	}

	var errs []string
	for _, p := range providers {
		code, err := p.fn(encrypted, passcode)
		if err == nil && code != "" {
			return code, nil
		}
		errs = append(errs, fmt.Sprintf("%s: %v", p.name, err))
	}

	return "", fmt.Errorf("tous les relais ont échoué (%s)", strings.Join(errs, " ; "))
}

func buildMultipartBody(fieldName, fileName string, payload []byte) (*bytes.Buffer, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		return nil, "", err
	}
	if _, err := io.Copy(part, bytes.NewReader(payload)); err != nil {
		return nil, "", err
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return &body, writer.FormDataContentType(), nil
}

func uploadTempSh(encrypted []byte, passcode string) (string, error) {
	body, contentType, err := buildMultipartBody("file", "relay.bin", encrypted)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest("POST", "https://temp.sh/upload", bytes.NewReader(body.Bytes()))
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(body.Len())
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", relayUserAgent)

	resp, err := relayHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	rawURL := strings.TrimSpace(string(respBytes))
	if !strings.HasPrefix(rawURL, "https://temp.sh/") {
		return "", fmt.Errorf("réponse inattendue: %s", rawURL)
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) == 0 || segments[0] == "" {
		return "", fmt.Errorf("ID introuvable dans l'URL: %s", rawURL)
	}

	return fmt.Sprintf("ts_%s-%s", segments[0], passcode), nil
}

func uploadX0At(encrypted []byte, passcode string) (string, error) {
	body, contentType, err := buildMultipartBody("file", "relay.bin", encrypted)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest("POST", "https://x0.at/", bytes.NewReader(body.Bytes()))
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(body.Len())
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", relayUserAgent)

	resp, err := relayHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	rawURL := strings.TrimSpace(string(respBytes))
	if !strings.HasPrefix(rawURL, "https://x0.at/") {
		return "", fmt.Errorf("réponse inattendue: %s", rawURL)
	}

	idx := strings.LastIndex(rawURL, "/")
	if idx == -1 || idx == len(rawURL)-1 {
		return "", fmt.Errorf("nom de fichier introuvable dans l'URL: %s", rawURL)
	}
	filename := rawURL[idx+1:]

	return fmt.Sprintf("x0_%s-%s", filename, passcode), nil
}

func uploadFilebin(encrypted []byte, passcode string) (string, error) {
	binID := generateRandomBinID()
	uploadURL := fmt.Sprintf("https://filebin.net/%s/relay.bin", binID)

	req, err := http.NewRequest("POST", uploadURL, bytes.NewReader(encrypted))
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(encrypted))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("User-Agent", relayUserAgent)

	resp, err := relayHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		respBytes, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	return fmt.Sprintf("fb_%s-%s", binID, passcode), nil
}

type downloadCandidate struct {
	method  string
	url     string
	headers map[string]string
}

// DownloadEncryptedBundle downloads and decrypts a bundle given its sharing code.
func DownloadEncryptedBundle(shareCode string) ([]byte, error) {
	shareCode = strings.TrimSpace(shareCode)
	idx := strings.LastIndex(shareCode, "-")
	if idx == -1 || idx == len(shareCode)-1 {
		return nil, fmt.Errorf("code de partage invalide (format attendu : ID-MOTDEPASSE)")
	}

	key := shareCode[:idx]
	passcode := shareCode[idx+1:]

	var candidates []downloadCandidate
	switch {
	case strings.HasPrefix(key, "ts_"):
		id := strings.TrimPrefix(key, "ts_")
		// temp.sh returns an HTML download page on GET and raw binary only on POST.
		candidates = append(candidates, downloadCandidate{
			method: "POST",
			url:    fmt.Sprintf("https://temp.sh/%s/relay.bin", id),
		})
	case strings.HasPrefix(key, "x0_"):
		file := strings.TrimPrefix(key, "x0_")
		candidates = append(candidates, downloadCandidate{
			method: "GET",
			url:    fmt.Sprintf("https://x0.at/%s", file),
		})
	case strings.HasPrefix(key, "fb_"):
		bin := strings.TrimPrefix(key, "fb_")
		candidates = append(candidates, downloadCandidate{
			method:  "GET",
			url:     fmt.Sprintf("https://filebin.net/%s/relay.bin", bin),
			headers: map[string]string{"Cookie": "verified=2024-05-24"},
		})
	case strings.HasPrefix(key, "http://") || strings.HasPrefix(key, "https://"):
		method := "GET"
		if parsed, err := url.Parse(key); err == nil && strings.EqualFold(parsed.Host, "temp.sh") {
			method = "POST"
		}
		candidates = append(candidates, downloadCandidate{method: method, url: key})
	case strings.Contains(key, "_"):
		parts := strings.SplitN(key, "_", 2)
		candidates = append(candidates,
			downloadCandidate{method: "GET", url: fmt.Sprintf("https://%s.uguu.se/%s", parts[0], parts[1])},
			downloadCandidate{method: "GET", url: fmt.Sprintf("https://h.uguu.se/%s", parts[1])},
			downloadCandidate{method: "GET", url: fmt.Sprintf("https://n.uguu.se/%s", parts[1])},
		)
	default:
		candidates = append(candidates,
			downloadCandidate{method: "GET", url: "https://h.uguu.se/" + key},
			downloadCandidate{method: "GET", url: "https://n.uguu.se/" + key},
		)
	}

	var lastErr error
	var cipherText []byte

	for _, c := range candidates {
		req, err := http.NewRequest(c.method, c.url, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", relayUserAgent)
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}

		resp, err := relayHTTPClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}

		if resp.StatusCode == http.StatusOK {
			data, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err == nil && len(data) > 0 {
				cipherText = data
				lastErr = nil
				break
			}
			if err != nil {
				lastErr = err
			} else {
				lastErr = fmt.Errorf("réponse vide sur %s", c.url)
			}
		} else {
			resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d sur %s", resp.StatusCode, c.url)
		}
	}

	if len(cipherText) == 0 {
		return nil, fmt.Errorf("impossible de récupérer le bundle (expiré ou indisponible): %v", lastErr)
	}

	plainText, err := DecryptPayload(cipherText, passcode)
	if err != nil {
		return nil, fmt.Errorf("échec de déchiffrement (mot de passe erroné ou données corrompues): %w", err)
	}

	return plainText, nil
}
