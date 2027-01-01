package alerts

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// kyiv is the number of the city in the official list.
const kyiv = 31

// area is a district, or a whole region when the district is empty.
type area struct {
	region   int
	district string
}

// cityHome: three cities stand next to the regions in the official list and
// not inside.
var cityHome = map[string]area{
	"564":  {12, "запорізький"},
	"926":  {17, "миколаївський"},
	"1293": {22, "харківський"},
}

// panelNames: the panel keeps some names from before a renaming.
var panelNames = map[string]string{
	"новомосковський":     "самарівський",
	"новоград-волинський": "звягельський",
	"червоноградський":    "шептицький",
}

// districtKey writes the name of a district in one way: small letters, one
// kind of apostrophe, without the word "район".
func districtKey(name string) string {
	key := strings.NewReplacer(" район", "", "’", "'").Replace(name)
	key = strings.ToLower(strings.TrimSpace(key))
	if now, isRenamed := panelNames[key]; isRenamed {
		return now
	}
	return key
}

// places says which district every number of the official list belongs to.
type places struct {
	byID  map[string]area
	known map[area]bool
}

// place is one entry of the official list, with the entries inside it.
type place struct {
	ID       string  `json:"regionId"`
	Name     string  `json:"regionName"`
	Children []place `json:"regionChildIds"`
}

// readPlaces reads the official list of regions, districts and communities.
func readPlaces(raw []byte) (*places, error) {
	var list struct{ States []place }
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	made := &places{map[string]area{}, map[area]bool{}}
	for _, state := range list.States {
		if home, isCity := cityHome[state.ID]; isCity {
			made.add(state.ID, home)
			continue
		}
		region, err := strconv.Atoi(state.ID)
		if err != nil {
			return nil, err
		}
		made.add(state.ID, area{region, ""})
		for _, child := range state.Children {
			where := area{region, districtKey(child.Name)}
			made.add(child.ID, where)
			for _, community := range child.Children {
				made.add(community.ID, where)
			}
		}
	}
	if !made.known[area{kyiv, ""}] {
		return nil, errors.New("the list of regions has no Kyiv")
	}
	return made, nil
}

func (p *places) add(id string, where area) {
	p.byID[id] = where
	p.known[where] = true
}
