// Package config reads the file with the panels and the sources of values.
//
// The list of panels has the same format as panels.json of tools/panels.py
// in the USP Mini repository, so one file can serve both programs.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxPanels    = 32        // more than a home has; keeps the load small
	maxFileBytes = 64 * 1024 // far more than 32 panels need
	maxNameChars = 40        // longer names do not fit on the page
	defaultUser  = "admin"   // login name of the panel's own web page
)

// hostPattern allows an IPv4 address or a network name, with or without a port.
var hostPattern = regexp.MustCompile(`^[a-zA-Z0-9.-]{1,253}(:([0-9]{1,5}))?$`)

// Panel is one panel from the file.
type Panel struct {
	Name string `json:"name"`
	Host string `json:"host"`
	User string `json:"user,omitempty"`
}

// File is everything that the file can hold. Only the panels are needed.
type File struct {
	Panels   []Panel             `json:"panels"`
	Language string              `json:"language,omitempty"` // of the values on the panels
	Sources  map[string]Source   `json:"sources,omitempty"`
	Show     map[string][]string `json:"show,omitempty"` // panel name: its sources

	// SettingsCopies asks the Hub to keep copies of the settings of the panels.
	SettingsCopies bool `json:"settingsCopies,omitempty"`

	Groups []Group `json:"groups,omitempty"` // panels that work together

	Timezone  string              `json:"timezone,omitempty"` // of the panels
	Calendars map[string]Calendar `json:"calendars,omitempty"`

	Notify *Notify `json:"notify,omitempty"` // messages to the phone
	Rules  []Rule  `json:"rules,omitempty"`  // messages about values

	// AlertServer asks the Hub to tell the panels about alerts too.
	AlertServer bool `json:"alertServer,omitempty"`

	// ShareData asks the Hub to load weather, rates and schedules for the panels.
	ShareData bool `json:"shareData,omitempty"`
}

// Load reads the file and checks everything in it.
func Load(path string) (*File, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxFileBytes {
		return nil, fmt.Errorf("the file is larger than %d bytes", maxFileBytes)
	}
	return Parse(raw)
}

// Parse turns the text of the file into checked values.
func Parse(raw []byte) (*File, error) {
	var file File
	// Some Windows editors put an invisible mark at the start of the file.
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields() // a password written here is refused
	if err := decoder.Decode(&file); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("there is extra text after the list")
	}
	if len(file.Panels) == 0 {
		return nil, errors.New(`"panels" must be a list with at least one panel`)
	}
	if len(file.Panels) > maxPanels {
		return nil, fmt.Errorf("more than %d panels", maxPanels)
	}
	if err := checkAll(file.Panels); err != nil {
		return nil, err
	}
	if err := checkSources(&file); err != nil {
		return nil, err
	}
	if err := checkGroups(&file); err != nil {
		return nil, err
	}
	if file.Notify != nil {
		if err := file.Notify.check(); err != nil {
			return nil, err
		}
	}
	if err := checkRules(&file); err != nil {
		return nil, err
	}
	return &file, checkCalendars(&file)
}

// checkAll checks the panels one by one and fills in the usual login name.
func checkAll(panels []Panel) error {
	names, hosts := map[string]bool{}, map[string]bool{}
	for i := range panels {
		panel := &panels[i]
		if panel.User == "" {
			panel.User = defaultUser
		}
		if err := check(*panel); err != nil {
			return fmt.Errorf("panel %d: %w", i+1, err)
		}
		key := strings.ToLower(panel.Name)
		if names[key] {
			return fmt.Errorf("two panels have the name %q", panel.Name)
		}
		names[key] = true
		// The same panel twice would get two requests at a time.
		host := sameHost(panel.Host)
		if hosts[host] {
			return fmt.Errorf("two panels have the address %q", panel.Host)
		}
		hosts[host] = true
	}
	return nil
}

// sameHost writes an address in one way: small letters, no dot at the end and
// no port when it is the usual 80.
func sameHost(host string) string {
	name, port, _ := strings.Cut(strings.ToLower(host), ":")
	name = strings.TrimSuffix(name, ".")
	if number, _ := strconv.Atoi(port); number != 0 && number != 80 {
		return fmt.Sprintf("%s:%d", name, number)
	}
	return name
}

// HasAddress says whether one of the panels has this address already.
func HasAddress(panels []Panel, host string) bool {
	return slices.ContainsFunc(panels, func(one Panel) bool { return sameHost(one.Host) == sameHost(host) })
}

// ErrPanel means that a name or an address of a panel cannot be right.
var ErrPanel = errors.New("wrong panel")

// NewPanel makes a panel that is not in the file.
func NewPanel(name, host string) (Panel, error) {
	made := Panel{Name: name, Host: host, User: defaultUser}
	if err := check(made); err != nil {
		return Panel{}, fmt.Errorf("%w: %w", ErrPanel, err)
	}
	return made, nil
}

// check looks at the values of one panel.
func check(panel Panel) error {
	if strings.TrimSpace(panel.Name) == "" ||
		utf8.RuneCountInString(panel.Name) > maxNameChars {
		return fmt.Errorf(`"name" must have 1 to %d characters`, maxNameChars)
	}
	if strings.ContainsFunc(panel.Name+panel.User, unicode.IsControl) ||
		strings.ContainsAny(panel.User, `"\:`) {
		return errors.New(`"name" or "user" has a character that is not allowed`)
	}
	match := hostPattern.FindStringSubmatch(panel.Host)
	if match == nil {
		return errors.New(`"host" must be only an address, without http://`)
	}
	if port, err := strconv.Atoi(match[2]); match[2] != "" &&
		(err != nil || port < 1 || port > 65535) {
		return errors.New(`"host" has a wrong port`)
	}
	return nil
}
