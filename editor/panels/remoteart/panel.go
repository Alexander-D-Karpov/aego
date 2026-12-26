package remoteart

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/sysopen"
	"go.akarpov.ru/aego/engine/i18n"
	art "go.akarpov.ru/aego/modules/art/document"
	"go.akarpov.ru/aego/tools/artstudio/host"
	"go.akarpov.ru/aego/tools/artstudio/remote"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	ID   = "remoteart"
	Icon = "panel.game"
)

type pairDecision struct {
	perms    remote.Permissions
	approved bool
}
type pairPrompt struct {
	name  string
	reply chan pairDecision
}
type Panel struct {
	pending              *pairPrompt
	allowDraw, allowSave bool

	mu                            sync.Mutex
	host                          *remote.Host
	docs                          remote.DocumentProvider
	onMain                        func(func())
	srv                           *http.Server
	ln                            net.Listener
	addr                          string
	nonce                         string
	compatWS                      bool
	listenAddr, certFile, keyFile string
	secure                        bool
	errText                       string
	copied                        bool
	qrURL                         string
	qr                            *qrMatrix
}

func New(docs remote.DocumentProvider) *Panel {
	if docs == nil {
		docs = host.New()
	}
	h := newDocumentHost(docs)
	if dir := findBuiltArtStudioDir(); dir != "" {
		h.SetStaticDir(dir)
	}
	return &Panel{
		docs:       docs,
		host:       h,
		listenAddr: net.JoinHostPort(detectLANIP(), fmt.Sprint(remote.DefaultPort)),
	}
}

func newDocumentHost(docs remote.DocumentProvider) *remote.Host {
	if sink, ok := docs.(interface {
		SaveRemoteSnapshot(string, *art.Snapshot, []byte) error
	}); ok {
		return remote.NewHost(docs, sink.SaveRemoteSnapshot)
	}
	return remote.NewHost(docs, nil)
}

func (p *Panel) SetMainThread(fn func(func())) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onMain = fn
	if p.host != nil {
		p.host.SetMainThread(fn)
	}
}

func findBuiltArtStudioDir() string {
	candidates := []string{
		".cache/artstudio",
		".cache/artstudio-release",
	}
	if wd, err := os.Getwd(); err == nil {
		// Ищем вверх по дереву, если редактор запущен из подпапки проекта (например examples/platformer)
		cur := wd
		for range 5 {
			candidates = append(candidates,
				filepath.Join(cur, ".cache", "artstudio"),
				filepath.Join(cur, ".cache", "artstudio-release"),
			)
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(filepath.Join(c, "artstudio.wasm")); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func (p *Panel) ensureHost() {
	if p.docs == nil {
		p.docs = host.New()
	}
	if p.host == nil {
		p.host = newDocumentHost(p.docs)
		if p.onMain != nil {
			p.host.SetMainThread(p.onMain)
		}
		if dir := findBuiltArtStudioDir(); dir != "" {
			p.host.SetStaticDir(dir)
		}
	}
}

func detectLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				return ip4.String()
			}
		}
	}
	return "127.0.0.1"
}

func (p *Panel) ID() string { return ID }

func (p *Panel) Title() string {
	return i18n.Tr("editor.remoteart.title", "Remote Art Studio")
}

func (p *Panel) StartServer(bindAddr string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureHost()
	if p.ln != nil {
		return nil
	}
	if dir := findBuiltArtStudioDir(); dir != "" {
		p.host.SetStaticDir(dir)
	}
	fail := func(err error) error { p.errText = err.Error(); return err }
	if bindAddr == "" {
		bindAddr = p.listenAddr
	}
	host, _, err := net.SplitHostPort(bindAddr)
	if err != nil {
		return fail(err)
	}
	if host == "" || net.ParseIP(host) != nil && net.ParseIP(host).IsUnspecified() {
		return fail(fmt.Errorf("%s", i18n.Tr("editor.remoteart.choose_address", "Choose a specific local address for the pairing link.")))
	}
	var cert tls.Certificate
	if !p.compatWS {
		cert, err = tls.LoadX509KeyPair(p.certFile, p.keyFile)
		if err != nil {
			return fail(err)
		}
	}
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return fail(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	authority := net.JoinHostPort(host, port)
	scheme := "http"
	if !p.compatWS {
		scheme = "https"
		ln = tls.NewListener(ln, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}})
	}
	handler := p.host.Handler()
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Host, authority) {
			http.Error(w, "unexpected host", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Scheme != scheme || !strings.EqualFold(u.Host, authority) || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
				http.Error(w, "unexpected origin", http.StatusForbidden)
				return
			}
		}
		handler.ServeHTTP(w, r)
	})}
	p.host.SetPairApproval(p.approveDevice)
	p.ln, p.srv, p.addr, p.secure = ln, srv, authority, !p.compatWS
	p.nonce = p.host.IssuePairingNonce()
	p.errText, p.copied = "", false
	go func() { _ = srv.Serve(ln) }()

	return nil
}

func (p *Panel) approveDevice(ctx context.Context, name string) (remote.Permissions, bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	prompt := &pairPrompt{name: name, reply: make(chan pairDecision, 1)}
	p.mu.Lock()
	if p.pending != nil || p.ln == nil {
		p.mu.Unlock()
		return remote.Permissions{}, false
	}
	p.pending = prompt
	p.allowDraw, p.allowSave = true, false
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		if p.pending == prompt {
			p.pending = nil
		}
		p.mu.Unlock()
	}()
	select {
	case d := <-prompt.reply:
		return d.perms, d.approved
	case <-ctx.Done():
		return remote.Permissions{}, false
	}
}

func (p *Panel) drawApproval(ui *core.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending == nil {
		return
	}
	widgets.LabelWrapped(ui, fmt.Sprintf(i18n.Tr("editor.remoteart.pair_request", "Device requesting access: %s"), p.pending.name), true)
	widgets.Checkbox(ui, i18n.Tr("editor.remoteart.allow_draw", "Allow drawing"), &p.allowDraw)
	widgets.Checkbox(ui, i18n.Tr("editor.remoteart.allow_save", "Allow saving to disk"), &p.allowSave)
	approve := widgets.Button(ui, i18n.Tr("editor.remoteart.approve", "Approve device"))
	if approve || widgets.Button(ui, i18n.Tr("editor.remoteart.reject", "Reject device")) {
		p.pending.reply <- pairDecision{perms: remote.Permissions{CanDraw: p.allowDraw, CanSave: p.allowSave}, approved: approve}
		p.pending = nil
	}
}

// Update expires abandoned gestures even when this panel is hidden.
func (p *Panel) Update() {
	if p.ln != nil {
		p.host.ExpireLeases()
	}
}

func (p *Panel) StopServer() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.srv != nil {
		_ = p.srv.Close()
		p.srv = nil
	}
	if p.ln != nil {
		_ = p.ln.Close()
		p.ln = nil
	}
	if p.pending != nil {
		p.pending.reply <- pairDecision{}
		p.pending = nil
	}
	if p.host != nil {
		p.host.Disconnect()
	}
	p.addr = ""
	p.nonce = ""
	p.qrURL = ""
	p.qr = nil
	p.copied = false
}

func (p *Panel) drawLinkRow(ui *core.Context, displayURL, targetURL string, copied bool) {
	row := ui.Cursor().Next(0)
	copyLabel := i18n.Tr("editor.remoteart.copy", "Copy")
	if copied {
		copyLabel = i18n.Tr("editor.remoteart.copied", "Copied")
	}
	copyW := max(float32(56), ui.TextSize(copyLabel).X+18)
	gap := ui.Theme.Spacing
	copyRect := mathx.Rect{X: row.X + row.W - copyW, Y: row.Y, W: copyW, H: row.H}
	linkMaxW := max(0, row.W-copyW-gap)

	label := widgets.Elide(ui, displayURL, linkMaxW)
	linkW := min(linkMaxW, ui.TextSize(label).X)
	linkRect := mathx.Rect{X: row.X, Y: row.Y, W: linkW, H: row.H}
	linkID := ui.ID("remoteart.link")
	clicked := ui.Clicked(linkID, linkRect)

	col := ui.Theme.Accent
	if ui.Hot() == linkID {
		ui.SetCursorShape(core.CursorPointer)
	}
	ui.Text(label, mathx.Vec2{X: linkRect.X, Y: ui.TextY(linkRect)}, col)
	ui.Rect(mathx.Rect{X: linkRect.X, Y: linkRect.Y + linkRect.H - 2, W: linkRect.W, H: 1}, col)

	if clicked {
		if err := sysopen.Open(targetURL); err != nil {
			p.mu.Lock()
			p.errText = err.Error()
			p.mu.Unlock()
		}
	}
	if widgets.ButtonRect(ui, ui.ID("remoteart.copy"), copyRect, copyLabel) && ui.Clipboard != nil {
		ui.Clipboard.SetText(targetURL)
		p.mu.Lock()
		p.copied = true
		p.mu.Unlock()
	}
}

func (p *Panel) drawQR(f *services.Frame, url string) {
	if p.qrURL != url {
		p.qr = encodeQR(url)
		p.qrURL = url
	}
	ui := f.UI
	th := &ui.Theme
	cur := ui.Cursor()
	if p.qr == nil {
		return
	} // The full pairing link is also available through Copy.
	const quiet = 4
	totalModules := p.qr.size + quiet*2
	side := min(cur.W-8, float32(168))
	if side < float32(totalModules) {
		return
	}
	mod := float32(int(side / float32(totalModules)))
	if mod < 1 {
		mod = 1
	}
	qrSize := mod * float32(totalModules)
	box := cur.Next(qrSize + 10)
	ox := box.X + (box.W-qrSize)*0.5
	oy := box.Y + 5

	frameRect := mathx.Rect{X: ox - 1, Y: oy - 1, W: qrSize + 2, H: qrSize + 2}
	ui.Outline(frameRect, th.Border)
	ui.Rect(mathx.Rect{X: ox, Y: oy, W: qrSize, H: qrSize}, mathx.White)
	dark := mathx.White
	dark.R, dark.G, dark.B = 0, 0, 0
	for y := range p.qr.size {
		for x := range p.qr.size {
			if p.qr.at(x, y) {
				ui.Rect(mathx.Rect{
					X: ox + float32(x+quiet)*mod,
					Y: oy + float32(y+quiet)*mod,
					W: mod,
					H: mod,
				}, dark)
			}
		}
	}
}

func (p *Panel) Draw(f *services.Frame, _ mathx.Rect) {
	ui := f.UI
	th := &ui.Theme
	p.ensureHost()
	widgets.HeaderIcon(ui, Icon, i18n.Tr("editor.remoteart.connections", "Server and devices"), false)

	p.mu.Lock()
	running := p.ln != nil
	addr := p.addr
	nonce := p.nonce
	errText := p.errText
	copied := p.copied
	p.mu.Unlock()

	if !running {
		widgets.TextFieldRect(ui, ui.ID("address"), widgets.Field(ui, i18n.Tr("editor.remoteart.address", "LAN address and port")), &p.listenAddr, false)
		widgets.Checkbox(ui, i18n.Tr("editor.remoteart.insecure", "Use unencrypted HTTP on this LAN"), &p.compatWS)
		if !p.compatWS {
			widgets.TextFieldRect(ui, ui.ID("cert"), widgets.Field(ui, i18n.Tr("editor.remoteart.cert", "Trusted TLS certificate (PEM)")), &p.certFile, false)
			widgets.TextFieldRect(ui, ui.ID("key"), widgets.Field(ui, i18n.Tr("editor.remoteart.key", "TLS private key file")), &p.keyFile, false)
		}
		if widgets.Button(ui, i18n.Tr("editor.remoteart.start", "Start LAN Server")) {
			_ = p.StartServer(p.listenAddr)
		}
	} else {
		scheme := "https"
		if !p.secure {
			scheme = "http"
		}
		displayURL := fmt.Sprintf("%s://%s", scheme, addr)
		pairURL := fmt.Sprintf("%s://%s/#nonce=%s", scheme, addr, nonce)
		p.drawLinkRow(ui, displayURL, pairURL, copied)
		p.drawQR(f, pairURL)

		row := ui.Cursor().Next(0)
		gap := th.Spacing
		halfW := (row.W - gap) * 0.5
		leftR := mathx.Rect{X: row.X, Y: row.Y, W: halfW, H: row.H}
		rightR := mathx.Rect{X: row.X + halfW + gap, Y: row.Y, W: halfW, H: row.H}
		if widgets.ButtonRect(ui, ui.ID("remoteart.new_qr"), leftR, i18n.Tr("editor.remoteart.new_qr", "New QR")) {
			p.mu.Lock()
			p.nonce = p.host.IssuePairingNonce()
			p.copied = false
			p.mu.Unlock()
		}
		if widgets.ButtonRect(ui, ui.ID("remoteart.stop"), rightR, i18n.Tr("editor.remoteart.stop", "Stop")) {
			p.StopServer()
		}
	}

	if errText != "" {
		widgets.LabelWrapped(ui, errText, true)
	}

	p.drawApproval(ui)
	devs := p.host.Devices()
	if len(devs) > 0 {
		widgets.Separator(ui)
		for i, d := range devs {
			if d.Revoked {
				continue
			}
			row := ui.Cursor().Next(0)
			if !d.Revoked {
				revLabel := i18n.Tr("editor.remoteart.revoke", "Revoke")
				revW := max(float32(58), ui.TextSize(revLabel).X+16)
				revR := mathx.Rect{X: row.X + row.W - revW, Y: row.Y, W: revW, H: row.H}
				name := widgets.Elide(ui, d.DeviceName, max(0, row.W-revW-th.Spacing))
				ui.Text(name, mathx.Vec2{X: row.X, Y: ui.TextY(row)}, th.Text)
				if widgets.ButtonRect(ui, core.IDSeq(ui.ID("remoteart.revoke"), i), revR, revLabel) {
					p.host.RevokeDevice(d.Token)
				}
			} else {
				ui.Text(widgets.Elide(ui, d.DeviceName+" (Revoked)", row.W), mathx.Vec2{X: row.X, Y: ui.TextY(row)}, th.TextDim)
			}
		}
	}
}
