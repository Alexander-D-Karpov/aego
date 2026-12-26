package remoteart

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.akarpov.ru/aego/tools/artstudio/remote"
)

func TestPairOverTrustedTLSWithDesktopDecision(t *testing.T) {
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	cert := fixture.TLS.Certificates[0]
	private, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := New(nil)
	p.certFile, p.keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	for path, block := range map[string]pem.Block{
		p.certFile: {Type: "CERTIFICATE", Bytes: cert.Certificate[0]},
		p.keyFile:  {Type: "PRIVATE KEY", Bytes: private},
	} {
		if err := os.WriteFile(path, pem.EncodeToMemory(&block), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.StartServer("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer p.StopServer()
	client := fixture.Client()
	client.Timeout = 5 * time.Second
	endpoint := "https://" + p.addr
	r, err := client.Get(endpoint + "/")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 200 || r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
		t.Fatal("pairing page did not use trusted TLS")
	}
	req, err := http.NewRequest("GET", endpoint+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://example.invalid")
	r, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatal("accepted different origin")
	}
	body, _ := json.Marshal(map[string]string{"nonce": p.nonce, "deviceName": "Tablet"})
	type result struct {
		status int
		err    error
	}
	post := func() result {
		r, err := client.Post(endpoint+"/api/art/pair", "application/json", bytes.NewReader(body))
		if err != nil {
			return result{err: err}
		}
		defer r.Body.Close()
		return result{status: r.StatusCode}
	}
	done := make(chan result, 1)
	go func() { done <- post() }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		prompt := p.pending
		if prompt != nil {
			if p.allowSave || !p.allowDraw || prompt.name != "Tablet" {
				p.mu.Unlock()
				t.Fatal("unexpected pairing defaults")
			}
			prompt.reply <- pairDecision{approved: true, perms: remote.Permissions{CanDraw: true}}
			p.pending = nil
		}
		p.mu.Unlock()
		if prompt != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("desktop pairing request missing")
		}
		time.Sleep(time.Millisecond)
	}
	if got := <-done; got.err != nil || got.status != http.StatusOK {
		t.Fatalf("pair: %+v", got)
	}
	if devices := p.host.Devices(); len(devices) != 1 || devices[0].Permissions.CanSave || !devices[0].Permissions.CanDraw {
		t.Fatal("incorrect device rights")
	}
	if got := post(); got.err != nil || got.status != http.StatusUnauthorized {
		t.Fatalf("reused link: %+v", got)
	}
}
