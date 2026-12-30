package photos

import (
	"slices"
	"testing"
)

// TestReadXMPFlatSubject: dc:subject keywords are flat ("AC/DC" stays one
// tag); the hierarchical lists still split.
func TestReadXMPFlatSubject(t *testing.T) {
	var m Meta

	readXMP([]byte(`<x:xmpmeta><rdf:Description>
<dc:subject><rdf:Bag><rdf:li>AC/DC</rdf:li><rdf:li>Concert</rdf:li></rdf:Bag></dc:subject>
<lr:hierarchicalSubject><rdf:Bag><rdf:li>Places|Berlin|Mitte</rdf:li><rdf:li>People|Anna</rdf:li></rdf:Bag></lr:hierarchicalSubject>
</rdf:Description></x:xmpmeta>`), &m, "xmp")

	wants := []string{"AC/DC", "Concert", "Mitte"}
	for wantIndex := range wants {
		if !slices.Contains(m.Tags, wants[wantIndex]) {
			t.Errorf("tags %v: %s missing", m.Tags, wants[wantIndex])
		}
	}

	if slices.Contains(m.Tags, "DC") || !slices.Equal(m.Persons, []string{"Anna"}) {
		t.Errorf("tags %v, persons %v", m.Tags, m.Persons)
	}
}
