package source

import (
	"bufio"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

// short writes the values of a screen in one line.
func short(screen values.Screen) string {
	text := screen.Status + "|"
	for _, item := range screen.Items {
		text += fmt.Sprintf("%s=%v%s ", item.Name, item.Value, item.State)
	}
	return strings.TrimSpace(text)
}

// readUPS starts a made-up UPS server that gives one answer.
func readUPS(t *testing.T, answer string) (values.Screen, error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		if line, _ := bufio.NewReader(connection).ReadString('\n'); line == "LIST VAR home\n" {
			fmt.Fprint(connection, answer)
		}
	}()
	reader, err := New(config.Source{Type: "nut", Title: "UPS", UPS: "home",
		Address: listener.Addr().String()}, "en", Tokens{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return reader.Read(ctx)
}

func TestUPS(t *testing.T) {
	const begin, end = "BEGIN LIST VAR home\n", "END LIST VAR home\n"
	battery := `VAR home battery.charge "38"` + "\n" + `VAR home battery.runtime "6130"` + "\n" +
		`VAR home ups.load "21.6"` + "\n" + `VAR home ups.status "OB DISCHRG"` + "\n"
	for name, test := range map[string]struct {
		answer, want string
		urgent       bool
	}{
		"on battery": {begin + battery + end, "On battery|Charge=38 Load=22 Time left=1:42", true},
		"on mains":   {begin + `VAR home ups.status "OL CHRG"` + "\n" + end, "On mains|Charge=<nil> Load=<nil> Time left=<nil>", false},
		"nonsense":   {begin + `VAR home battery.charge "140"` + "\n" + `VAR home ups.load "NaN"` + "\n" + end, "|Charge=<nil> Load=<nil> Time left=<nil>", false},
	} {
		screen, err := readUPS(t, test.answer)
		if err != nil || short(screen) != test.want || screen.Urgent != test.urgent {
			t.Errorf("%s: %q urgent=%v, %v", name, short(screen), screen.Urgent, err)
		}
	}
	for name, answer := range map[string]string{
		"unknown name": "ERR UNKNOWN-UPS\n", "cut off": begin + battery, "empty": "",
		"endless": strings.Repeat("VAR home a \"b\"\n", maxNUTAnswer/10),
	} {
		if _, err := readUPS(t, answer); err == nil {
			t.Errorf("%s: taken as an answer", name)
		}
	}
}

// readServer starts a made-up Proxmox server with its own certificate.
func readServer(t *testing.T, code int, body string) (values.Screen, error) {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api2/json/cluster/resources" || r.Header.Get("Authorization") != "PVEAPIToken=u@pve!hub=s" {
			t.Errorf("wrong request: %s %s", r.URL, r.Header.Get("Authorization"))
		}
		if code == http.StatusFound {
			w.Header().Set("Location", "https://elsewhere.example/")
		}
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(ca, block, 0o600); err != nil {
		t.Fatal(err)
	}
	source := config.Source{Type: "proxmox", Title: "Proxmox", URL: server.URL, CA: ca}
	reader, err := New(source, "en", Tokens{Proxmox: "u@pve!hub=s"})
	if err != nil {
		t.Fatal(err)
	}
	return reader.Read(context.Background())
}

func TestProxmox(t *testing.T) {
	list := func(entries ...string) string { return `{"data":[` + strings.Join(entries, ",") + `]}` }
	node := `{"type":"node","status":"online","cpu":0.5,"maxcpu":4,"mem":90,"maxmem":100}`
	small := `{"type":"node","status":"online","cpu":1,"maxcpu":1,"mem":0,"maxmem":100}`
	off := `{"type":"node","status":"offline"}`
	disks := `{"type":"storage","status":"available","disk":10,"maxdisk":100},
		{"type":"storage","status":"available","disk":96,"maxdisk":100},{"type":"storage","status":"unknown"}`
	guests := `{"type":"lxc","status":"running"},{"type":"qemu","status":"stopped"},{"type":"qemu","template":1}`
	for name, test := range map[string]struct{ body, want string }{
		"one server":      {list(node, disks, guests), "|CPU=50 Memory=90warn Storage=96bad VMs running=1/2"},
		"two servers":     {list(node, small), "|CPU=60 Memory=45 Storage=<nil> VMs running=<nil>"},
		"one is off":      {list(node, off), "|Servers=1/2bad Memory=90warn Storage=<nil> VMs running=<nil>"},
		"load is missing": {list(`{"type":"node","status":"online"}`), "|CPU=<nil> Memory=<nil> Storage=<nil> VMs running=<nil>"},
	} {
		screen, err := readServer(t, 200, test.body)
		if err != nil || short(screen) != test.want {
			t.Errorf("%s: %q, %v", name, short(screen), err)
		}
	}
	for name, code := range map[string]int{"refused": 401, "redirect": 302} {
		if _, err := readServer(t, code, "{}"); err == nil {
			t.Errorf("%s: taken as an answer", name)
		}
	}
	if _, err := readServer(t, 200, `{"data":[]}`); err == nil {
		t.Error("an empty list was taken")
	}
	if _, err := New(config.Source{Type: "proxmox"}, "en", Tokens{}); err == nil {
		t.Error("no token is needed")
	}
}

func TestTextsFitEveryLanguage(t *testing.T) {
	list := `{"type":"node","status":"offline"},{"type":"node","status":"online","cpu":1,"maxcpu":1,"mem":1,"maxmem":1},
		{"type":"storage","status":"available","disk":1,"maxdisk":1},{"type":"lxc","status":"running"}`
	var resources []resource
	if err := json.Unmarshal([]byte("["+list+"]"), &resources); err != nil {
		t.Fatal(err)
	}
	title := strings.Repeat("Ї", 16) // the longest one allowed
	for language, text := range words {
		found := map[string]string{"ups.status": "OB", "battery.charge": "100", "ups.load": "999", "battery.runtime": "9999999"}
		ups := nut{config.Source{Title: title}, text}.screen(found)
		server := values.Screen{Title: title, TTL: freshFor, Keep: keepFor, Layout: "cards",
			Items: proxmox{words: text}.items(resources)}
		for _, screen := range []values.Screen{ups, server} {
			board := values.NewBoard([]string{"a"}, nil)
			if err := board.Put("a", screen, time.Now()); err != nil {
				t.Errorf("%s: %v", language, err)
			}
		}
	}
}
