package source

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

const maxProxmoxAnswer = 4 * 1024 * 1024 // bytes; thousands of machines fit

// proxmox reads the state of a Proxmox VE server or cluster.
type proxmox struct {
	config.Source
	words  texts
	token  string // user@realm!name=secret, with the role PVEAuditor
	client *http.Client
}

// resource is one line of the list /cluster/resources. A nil value is one
// that the server did not send.
type resource struct {
	Type     string   `json:"type"`
	Status   string   `json:"status"`
	Template int      `json:"template"`
	CPU      *float64 `json:"cpu"`
	MaxCPU   *float64 `json:"maxcpu"`
	Mem      *float64 `json:"mem"`
	MaxMem   *float64 `json:"maxmem"`
	Disk     *float64 `json:"disk"`
	MaxDisk  *float64 `json:"maxdisk"`
}

// newProxmox prepares the connection. The certificate of the server is
// always checked, with its own authority when the file names one.
func newProxmox(source config.Source, text texts, token string) (Reader, error) {
	if token == "" {
		return nil, errors.New("set PROXMOX_TOKEN for a source of the type proxmox")
	}
	secure := &tls.Config{}
	if source.CA != "" {
		file, err := os.ReadFile(source.CA)
		if err != nil {
			return nil, err
		}
		secure.RootCAs = x509.NewCertPool()
		if !secure.RootCAs.AppendCertsFromPEM(file) {
			return nil, fmt.Errorf("%s holds no certificate", source.CA)
		}
	}
	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: secure, DisableKeepAlives: true},
		// The token must not be sent on to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return proxmox{source, text, token, client}, nil
}

// Read asks for the list of servers, machines and storages once.
func (p proxmox) Read(ctx context.Context) (values.Screen, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		p.URL+"/api2/json/cluster/resources", nil)
	if err != nil {
		return values.Screen{}, err
	}
	request.Header.Set("Authorization", "PVEAPIToken="+p.token)
	reply, err := p.client.Do(request)
	if err != nil {
		return values.Screen{}, err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return values.Screen{}, fmt.Errorf("Proxmox answered HTTP %d", reply.StatusCode)
	}
	var answer struct {
		Data []resource `json:"data"`
	}
	err = json.NewDecoder(io.LimitReader(reply.Body, maxProxmoxAnswer)).Decode(&answer)
	if err != nil {
		return values.Screen{}, err
	}
	if len(answer.Data) == 0 {
		return values.Screen{}, errors.New("Proxmox sent an empty list: does the token have the role PVEAuditor?")
	}
	return values.Screen{Title: p.Title, TTL: freshFor, Keep: keepFor,
		Layout: "cards", Items: p.items(answer.Data)}, nil
}

// items makes the four values: processor, memory, the fullest storage and
// how many machines run.
func (p proxmox) items(list []resource) []values.Item {
	var nodes, online []resource
	var fullest *float64
	guests, running := 0, 0
	for _, entry := range list {
		switch {
		case entry.Type == "node":
			nodes = append(nodes, entry)
			if entry.Status == "online" {
				online = append(online, entry)
			}
		case entry.Type == "storage" && entry.Status == "available":
			used := percent(entry.Disk, entry.MaxDisk)
			if used != nil && (fullest == nil || *used > *fullest) {
				fullest = used
			}
		case (entry.Type == "qemu" || entry.Type == "lxc") && entry.Template == 0:
			guests++
			if entry.Status == "running" {
				running++
			}
		}
	}
	cpu, memory := usage(online)
	machines := values.Item{Name: p.words.guests}
	if guests > 0 { // an empty list can also mean that the token may not see them
		machines.Value = fmt.Sprintf("%d/%d", running, guests)
	}
	first := coloured(p.words.cpu, cpu, 80, 95)
	if len(online) < len(nodes) {
		// A server that is off matters more than the load of the others.
		first = values.Item{Name: p.words.nodes, State: "bad",
			Value: fmt.Sprintf("%d/%d", len(online), len(nodes))}
	}
	return []values.Item{first, coloured(p.words.memory, memory, 85, 95),
		coloured(p.words.storage, fullest, 80, 90), machines}
}

// usage is the load of all servers together in percent; a larger server
// counts more. A value that one of them did not send is not known.
func usage(nodes []resource) (cpu, memory *float64) {
	var busy, cores, used, size float64
	knownCPU, knownMemory := true, true
	for _, node := range nodes {
		if node.CPU == nil || node.MaxCPU == nil {
			knownCPU = false
		} else {
			busy += *node.CPU * *node.MaxCPU
			cores += *node.MaxCPU
		}
		if node.Mem == nil || node.MaxMem == nil {
			knownMemory = false
		} else {
			used += *node.Mem
			size += *node.MaxMem
		}
	}
	if knownCPU {
		cpu = percent(&busy, &cores)
	}
	if knownMemory {
		memory = percent(&used, &size)
	}
	return cpu, memory
}

// percent returns how much of total is used, or nil when it is not known.
func percent(used, total *float64) *float64 {
	if used == nil || total == nil || *total <= 0 {
		return nil
	}
	return new(100 * *used / *total)
}

// coloured is a value in percent, yellow above warn and red above bad.
func coloured(name string, value *float64, warn, bad float64) values.Item {
	item := percentItem(name, value)
	switch {
	case value == nil || *value <= warn:
	case *value > bad:
		item.State = "bad"
	default:
		item.State = "warn"
	}
	return item
}
