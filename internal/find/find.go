// Package find looks for USP Mini panels in the home network.
//
// It asks every address of the network once for /api/status and keeps those
// that answer like a panel. Only private networks of 254 addresses are asked.
package find

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

const (
	waitFor     = 1500 * time.Millisecond // for one address
	atOnce      = 128                     // addresses asked at the same time
	maxNetworks = 2                       // so that one search ends in 10 seconds
)

// ErrBusy means that a search is running already.
var ErrBusy = errors.New("the Hub is searching already")

// Found is a panel that is not in the list yet.
type Found struct {
	Host    string `json:"host"`
	Name    string `json:"name"`    // its network name
	Variant string `json:"variant"` // the build: board and options
	Version string `json:"version"`
}

// Reader asks one address for its state. panel.Client is the real one.
type Reader interface {
	Read(ctx context.Context, target config.Panel) (panel.Status, error)
}

// Finder searches the network, one search at a time.
type Finder struct {
	reader Reader
	mu     sync.Mutex
}

// New makes a finder.
func New(reader Reader) *Finder { return &Finder{reader: reader} }

// Search asks the networks of some known addresses: the one that the browser
// has used for the Hub, then those of the panels. Known panels are not asked.
func (f *Finder) Search(ctx context.Context, known []string, panels []config.Panel) ([]Found, error) {
	if !f.mu.TryLock() {
		return nil, ErrBusy
	}
	defer f.mu.Unlock()
	listed := map[netip.Addr]bool{}
	for _, target := range panels {
		known = append(known, target.Host)
		if address, ok := addressOf(target.Host); ok {
			listed[address] = true
		}
	}
	var (
		all    sync.WaitGroup
		mu     sync.Mutex
		result = []Found{}
		places = make(chan struct{}, atOnce)
	)
	for _, address := range addresses(networks(known)) {
		if listed[address] {
			continue
		}
		places <- struct{}{}
		all.Go(func() {
			defer func() { <-places }()
			if found, ok := f.ask(ctx, address); ok {
				mu.Lock()
				defer mu.Unlock()
				result = append(result, found)
			}
		})
	}
	all.Wait()
	slices.SortFunc(result, func(a, b Found) int { return cmp.Compare(a.Host, b.Host) })
	return result, nil
}

// ask says whether a panel answers at an address.
func (f *Finder) ask(ctx context.Context, address netip.Addr) (Found, bool) {
	ctx, cancel := context.WithTimeout(ctx, waitFor)
	defer cancel()
	target := config.Panel{Host: address.String(), User: "admin"}
	status, err := f.reader.Read(ctx, target)
	return Found{target.Host, status.Hostname, status.Variant, status.Version}, err == nil
}

// networks gives the home networks of some addresses, without repeats.
func networks(known []string) []netip.Prefix {
	var all []netip.Prefix
	for _, host := range known {
		address, ok := addressOf(host)
		if !ok || !address.Is4() || !address.IsPrivate() {
			continue
		}
		network := netip.PrefixFrom(address, 24).Masked()
		if !slices.Contains(all, network) && len(all) < maxNetworks {
			all = append(all, network)
		}
	}
	return all
}

// addressOf takes the IP address out of "192.168.1.5:8080".
func addressOf(host string) (netip.Addr, bool) {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	address, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return address.Unmap(), err == nil
}

// addresses lists all devices that the networks can have.
func addresses(networks []netip.Prefix) []netip.Addr {
	var all []netip.Addr
	for _, network := range networks {
		address := network.Addr()
		for range 254 {
			address = address.Next()
			all = append(all, address)
		}
	}
	return all
}
