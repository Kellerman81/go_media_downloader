package mediatype

import "testing"

// TestLibraryTypes: the lookups by Library type, player kind, config kind
// and group name agree.
func TestLibraryTypes(t *testing.T) {
	lts := LibraryTypes()
	for ltIndex := range lts {
		lt := lts[ltIndex]
		if LibraryTypeOf(lt.Type) == nil ||
			LibraryTypeOfConfigKind(lt.ConfigKind).Type != lt.Type ||
			LibraryTypeOfGroup(lt.Prefix+"EN").Type != lt.Type ||
			LibraryTypeOfPlayKind(lt.PlayKind).Type != lt.Type {
			t.Errorf("%s: lookups disagree", lt.Type)
		}
	}

	if s := LibraryTypeOfPlayKind(
		"episode",
	); s == nil || s.Type != "series" || !s.Episodes ||
		!s.AgeRated {
		t.Errorf("episode: %+v", s)
	}

	if LibraryTypeOfGroup("game_retro") != nil || LibraryTypeOf("game") != nil ||
		PlayKind("book") != "book" {
		t.Error("other groups and kinds")
	}
}
