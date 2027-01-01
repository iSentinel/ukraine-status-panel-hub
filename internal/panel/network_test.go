package panel

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// journalOf decodes a status with this journal.
func journalOf(t *testing.T, lines ...string) *Network {
	t.Helper()
	text := ""
	for i, line := range lines {
		if i > 0 {
			text += ","
		}
		text += fmt.Sprintf("%q", line)
	}
	status, err := decode([]byte(`{"miniAlert":"clear","uptime":100000,"wifiLog":[` + text + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	return &status.Network
}

// short writes losses in a form that is easy to compare.
func short(all []Loss) (text []string) {
	for _, one := range all {
		text = append(text, fmt.Sprintf("%d %s %d", one.At, one.Length, one.Reason))
	}
	return text
}

func TestLossesOfAnUltra(t *testing.T) {
	got := short(journalOf(t,
		"b2 +5s ip 3", "b2 +50s disc 4", "b2 +60s ip 3", // before the last start
		"b3 +0s boot 4", "b3 +2s join 0", "b3 +4s disc 4", "b3 +9s assoc 3", "b3 +10s ip 3", // the first join is no loss
		"b3 +100s disc 200", "b3 +101s disc 201", "b3 +108s ip 3",
		"b3 +200s join 0", "b3 +230s ip 3", // without a "disc"
		"nonsense", "b3 +300s rssi 60",
		"b3 +65000s disc 4", "b3 +65535s ip 3", // the clock has stopped
		"b3 +65535s disc 4").Losses())
	if want := []string{"100 8s 200", "200 30s 0", "-1 0s 4"}; !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestLossesOfAnESP32(t *testing.T) {
	status, err := decode([]byte(`{"miniAlert":"clear","uptime":900,"miniWifiDrops":{"count":6,"longestMs":9000,
		"last":[{"at":100,"ms":7500,"addressMs":1,"reason":201,"lastReason":4,"fails":1,"joins":0,"moves":0}]}}`))
	if got := short(status.Network.Losses()); err != nil || !slices.Equal(got, []string{"100 7.5s 201"}) || status.Network.Drops.Count != 6 {
		t.Errorf("got %q, %v", got, err)
	}
}

// Another form of the additions must not cost the alert state.
func TestStrangeNetworkValues(t *testing.T) {
	status, err := decode([]byte(`{"miniAlert":"active","wifiLog":5,"miniLink":"x"}`))
	if err != nil || status.Alert != "active" || len(status.Network.Losses()) != 0 {
		t.Errorf("%+v, %v", status, err)
	}
}

func TestNewUntimed(t *testing.T) {
	lost, back := "b3 +65535s disc 4", "b3 +65535s ip 3"
	old := journalOf(t, "b3 +9s ip 3", lost, back)
	for name, test := range map[string]struct {
		lines []string
		want  int
	}{
		"the same":     {[]string{"b3 +9s ip 3", lost, back}, 0},
		"still lost":   {[]string{"b3 +9s ip 3", lost, back, lost}, 0},
		"two more":     {[]string{"b3 +9s ip 3", lost, back, lost, back, lost, back}, 2},
		"old ones out": {[]string{lost, back, "b3 +65535s join 0", back}, 1},
	} {
		if got := journalOf(t, test.lines...).NewUntimed(old); got != test.want {
			t.Errorf("%s: %d, want %d", name, got, test.want)
		}
	}
}

func TestAnswerTime(t *testing.T) {
	status, err := read(t, "", answer(200, `{"miniAlert":"clear","answerMs":-5}`))
	if err != nil || status.AnswerMs < 0 || status.AnswerMs > time.Minute.Milliseconds() {
		t.Errorf("%d, %v", status.AnswerMs, err)
	}
}
