package alerts

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	key     = "0123456789abcdefghijklmnopqrstuv"
	regions = `{"states":[
		{"regionId":"9","regionName":"Дніпропетровська область","regionChildIds":[
			{"regionId":"47","regionName":"Нікопольський район","regionChildIds":[{"regionId":"351","regionName":"громада"}]},
			{"regionId":"42","regionName":"Кам’янський район","regionChildIds":[]}]},
		{"regionId":"14","regionName":"Київська область","regionChildIds":[{"regionId":"75","regionName":"Бучанський район"}]},
		{"regionId":"12","regionName":"Запорізька область","regionChildIds":[{"regionId":"149","regionName":"Запорізький район"}]},
		{"regionId":"564","regionName":"м. Запоріжжя"},
		{"regionId":"9999","regionName":"Автономна Республіка Крим"},
		{"regionId":"31","regionName":"м. Київ"}]}`
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// list gives the places of the made-up list.
func list(t *testing.T) *places {
	t.Helper()
	found, err := readPlaces([]byte(regions))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// official makes one entry of the official list.
func official(id, kind, what, level, since string) string {
	levels := `null`
	if level != "" {
		levels = `[{"alertLevel":"` + level + `"}]`
	}
	return `{"regionId":"` + id + `","regionType":"` + kind + `","activeAlerts":[{"type":"` + what + `","lastUpdate":"` + since + `","activeAlertLevels":` + levels + `}]}`
}

const (
	recent = "2026-12-25T11:00:00Z"
	old    = "2026-12-24T11:00:00Z"
)

// TestExample uses the bytes of tests/test_alert_relay.py and
// tests/test_alert_relay.cpp of USP Mini: panels at home know this form.
func TestExample(t *testing.T) {
	raw, _ := hex.DecodeString("555350480110000e" + hex.EncodeToString([]byte("бучанськ")))
	wanted, err := readRequest(bytes.NewReader(raw))
	if err != nil || wanted.region != 14 || wanted.district != "бучанськ" || !bytes.Equal(wanted.raw, raw) {
		t.Fatalf("%+v %v", wanted, err)
	}
	got := hex.EncodeToString(frame(key, raw, Red, time.UnixMilli(1798200000123)))
	if got != "5553504101020000000001a2ad127e7b"+"4437cec79196a39913dc04178f9c0bd0" {
		t.Error(got)
	}
}

func TestWrongRequests(t *testing.T) {
	for _, raw := range []string{"", "USPH", "GET / HTTP/1.1\r\n\r\n", "USPH\x02\x00\x00\x1f", "USPH\x01\x30\x00\x1f", "USPH\x01\x02\x00\x1fa"} {
		if _, err := readRequest(strings.NewReader(raw)); err == nil {
			t.Errorf("%q was taken", raw)
		}
	}
}

func TestNewKey(t *testing.T) {
	if one := NewKey(); !IsKey(one) || one == NewKey() || IsKey(key[1:]+"-") {
		t.Error("wrong key")
	}
}

func TestOfficialList(t *testing.T) {
	longOne := official("351", "Community", "AIR", "Red", old)
	for name, test := range map[string]struct {
		records []string
		want    map[area]Level
	}{
		"places": {[]string{official("9999", "State", "AIR", "Red", recent), official("75", "District", "AIR", "Yellow", recent),
			official("564", "State", "AIR", "Red", recent), official("47", "District", "ARTILLERY", "Red", recent)},
			map[area]Level{{9999, ""}: Red, {14, "бучанський"}: Yellow, {12, "запорізький"}: Red}},
		"community":      {[]string{official("351", "Community", "AIR", "Red", recent)}, map[area]Level{{9, "нікопольський"}: Red}},
		"long":           {[]string{longOne}, map[area]Level{{9, "нікопольський"}: Unknown}},
		"long and new":   {[]string{longOne, official("47", "District", "AIR", "Yellow", recent)}, map[area]Level{{9, "нікопольський"}: Yellow}},
		"new and long":   {[]string{official("47", "District", "AIR", "Yellow", recent), longOne}, map[area]Level{{9, "нікопольський"}: Yellow}},
		"long, district": {[]string{official("47", "District", "AIR", "Red", old)}, map[area]Level{{9, "нікопольський"}: Red}},
		"no level":       {[]string{official("47", "District", "AIR", "", recent)}, map[area]Level{{9, "нікопольський"}: Red}},
		"nothing":        {nil, map[area]Level{}},
	} {
		raw := "[" + strings.Join(test.records, ",") + "]"
		for _, text := range []string{raw, `{"regions":` + raw + `}`} {
			got, err := readOfficial([]byte(text), list(t), noon)
			if err != nil || !maps.Equal(got, test.want) {
				t.Errorf("%s: %v %v", name, got, err)
			}
		}
	}
}

// TestNoTime: the alert of a community without a time may have just begun.
func TestNoTime(t *testing.T) {
	inUA := `{"alerts":[{"alert_type":"air_raid","location_type":"hromada","location_title":"x","location_raion":"Нікопольський район","location_oblast_uid":9,"started_at":"` + recent + `"}]}`
	for name, test := range map[string]struct {
		read reader
		text string
	}{
		"lastUpdate": {readOfficial, "[" + official("351", "Community", "AIR", "Red", recent) + "]"},
		"started_at": {readAlertsInUA, inUA},
	} {
		with := `"` + name + `":"` + recent + `"`
		for change, want := range map[string]Level{with: Red, `"other":1`: Red, `"` + name + `":null`: Red, `"` + name + `":"` + old + `"`: Unknown} {
			got, err := test.read([]byte(strings.Replace(test.text, with, change, 1)), list(t), noon)
			if err != nil || got[area{9, "нікопольський"}] != want {
				t.Errorf("%s: %v %v", change, got, err)
			}
		}
	}
}

// TestStrangeAnswers: never a silent all-clear.
func TestStrangeAnswers(t *testing.T) {
	for _, raw := range []string{``, `null`, `{}`, `{"alerts":null}`, `{"error":"x"}`, `[{"regionId":"47"}]`, `[{}]`, `{"alerts":[{}]}`,
		`[{"regionId":"47","regionType":"District","activeAlerts":[{}]}]`, "[" + official("777", "District", "AIR", "Red", recent) + "]",
		`{"alerts":[{"alert_type":"air_raid","location_type":"oblast","location_oblast_uid":"777","started_at":"` + recent + `"}]}`} {
		for _, read := range []reader{readOfficial, readAlertsInUA} {
			if got, err := read([]byte(raw), list(t), noon); err == nil {
				t.Errorf("%s: %v", raw, got)
			}
		}
	}
	if _, err := readPlaces([]byte(`{"states":[]}`)); err == nil {
		t.Error("an empty list of regions")
	}
}

func TestAlertsInUA(t *testing.T) {
	item := func(kind, title, region, more string) string {
		return `{"alert_type":"air_raid","location_type":"` + kind + `","location_title":"` + title + `","location_oblast_uid":` + region + `,"started_at":"` + recent + `"` + more + `}`
	}
	got, err := readAlertsInUA([]byte(`{"alerts":[`+strings.Join([]string{
		item("oblast", "Автономна Республіка Крим", `"29"`, ``),
		item("raion", "Бучанський район", `14`, `,"alert_level":"yellow","finished_at":null`),
		item("hromada", "Нікопольська", `"9"`, `,"location_raion":"Нікопольський район"`),
		item("city", "м. Запоріжжя", `"12"`, ``),
		strings.Replace(item("hromada", "Кам'янська", `"9"`, `,"location_raion":"Кам'янський район"`), recent, old, 1),
		item("oblast", "м. Київ", `"31"`, `,"finished_at":"2026-12-25T11:30:00.000Z"`),
	}, ",")+`]}`), list(t), noon)
	want := map[area]Level{{9999, ""}: Red, {14, "бучанський"}: Yellow, {9, "нікопольський"}: Red, {12, ""}: Red, {9, "кам'янський"}: Unknown}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("%v %v", got, err)
	}
}

func TestLevel(t *testing.T) {
	said := func(age time.Duration, levels map[area]Level) answered {
		return answered{levels: levels, at: noon.Add(-age)}
	}
	district, other, region := area{9, "нікопольський"}, area{9, "кам'янський"}, area{9, ""}
	clear, silent := said(time.Second, nil), said(freshFor, map[area]Level{district: Red})
	for name, test := range map[string]struct {
		last  []answered
		where area
		want  Level
	}{
		"all clear":              {[]answered{clear, clear}, district, Clear},
		"one is silent":          {[]answered{clear, silent}, district, Unknown},
		"alert though one is":    {[]answered{said(0, map[area]Level{district: Yellow}), silent}, district, Yellow},
		"another district":       {[]answered{said(0, map[area]Level{other: Red})}, district, Clear},
		"any district of region": {[]answered{said(0, map[area]Level{other: Red})}, region, Red},
		"whole region":           {[]answered{said(0, map[area]Level{region: Red})}, district, Red},
		"never answered":         {make([]answered, 2), district, Unknown},
	} {
		if got := (&Server{last: test.last}).level(test.where, noon); got != test.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// TestServer runs the server with a made-up service and a panel.
func TestServer(t *testing.T) {
	var alert atomic.Value
	alert.Store("[]")
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/regions" {
			_, _ = io.WriteString(w, regions)
			return
		}
		_, _ = io.WriteString(w, alert.Load().(string))
	}))
	defer site.Close()
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	address := free.Addr().String()
	free.Close()
	folder := t.TempDir()
	s := New(Options{Listen: address, Key: key, Folder: folder})
	s.regions = site.URL + "/regions"
	s.services = []service{{"made up", site.URL, time.Second, readOfficial, ""}}
	s.last = make([]answered, 1)
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { s.Run(ctx); close(ended) }()

	ask := "USPH\x01\x00\x00\x1f"
	link := connect(t, s, address, ask)
	waitFor(t, link, Clear)
	if state := s.Snapshot(time.Now()); len(state.Panels) != 1 || !state.Services[0].Fresh {
		t.Errorf("%+v", state)
	}
	alert.Store("[" + official("31", "State", "AIR", "Red", recent) + "]")
	waitFor(t, link, Red)
	unknown := connect(t, s, address, "USPH\x01\x00\x03\x09")
	if _, err := io.ReadFull(unknown, make([]byte, 1)); err == nil {
		t.Error("an unknown place got an answer")
	}
	if _, err := os.Stat(filepath.Join(folder, regionsFile)); err != nil {
		t.Error(err)
	}
	link.Close()
	for len(s.Snapshot(time.Now()).Panels) > 0 {
		time.Sleep(10 * time.Millisecond) // noticed at once, not with the next message
	}
	cancel()
	<-ended
	if given := s.ForPanel(netip.MustParseAddr("192.168.1.5")); given["host"] != "192.168.1.5" || given["port"] == 0 || given["key"] != key {
		t.Errorf("%+v", given)
	}
}

// connect waits until the server knows the places and sends a request.
func connect(t *testing.T, s *Server, address, ask string) net.Conn {
	t.Helper()
	for !s.knows(area{31, ""}) {
		time.Sleep(10 * time.Millisecond)
	}
	link, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { link.Close() })
	_ = link.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.WriteString(link, ask)
	return link
}

// waitFor reads messages until one has the level.
func waitFor(t *testing.T, link net.Conn, want Level) {
	t.Helper()
	for {
		got := make([]byte, bodySize+signatureSize)
		if _, err := io.ReadFull(link, got); err != nil {
			t.Fatal(err)
		}
		if Level(got[5]) == want {
			return
		}
	}
}

func TestRegionsFromTheSavedList(t *testing.T) {
	site := httptest.NewServer(http.NotFoundHandler())
	defer site.Close()
	s := New(Options{Folder: t.TempDir()})
	s.regions = site.URL
	if _, err := s.askPlaces(t.Context()); err == nil {
		t.Error("no list at all")
	}
	if err := os.WriteFile(filepath.Join(s.options.Folder, regionsFile), []byte(regions), 0o600); err != nil {
		t.Fatal(err)
	}
	if found, err := s.askPlaces(t.Context()); err != nil || !found.known[area{14, "бучанський"}] {
		t.Error(err)
	}
}

func TestRefusedServiceIsLeftAlone(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) }))
	defer site.Close()
	if _, err := New(Options{}).download(t.Context(), site.URL, "secret"); err == nil || !strings.Contains(err.Error(), errRefused.Error()) || strings.Contains(err.Error(), "secret") {
		t.Error(err)
	}
}
