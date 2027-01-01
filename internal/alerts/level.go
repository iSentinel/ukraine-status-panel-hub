package alerts

// Level is what the server knows about the place of a panel. The numbers are
// those of the messages.
type Level byte

// All levels.
const (
	Clear   Level = 0
	Yellow  Level = 1
	Red     Level = 2
	Unknown Level = 3 // no alert is reported, but the all-clear is not certain
)

// importance says which of two levels counts: an alert goes before "unknown",
// and that goes before "clear".
var importance = map[Level]int{Clear: 0, Unknown: 1, Yellow: 2, Red: 3}

// worse gives the more important one of two levels.
func worse(a, b Level) Level {
	if importance[b] > importance[a] {
		return b
	}
	return a
}

func (l Level) String() string {
	return map[Level]string{Clear: "clear", Yellow: "yellow", Red: "red"}[min(l, Unknown)]
}
