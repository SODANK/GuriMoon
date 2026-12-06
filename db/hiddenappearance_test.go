package db

import "testing"

func TestHiddenAppearanceList(t *testing.T) {
	seen := map[[2]any]string{}
	for _, o := range hiddenAppearance {
		if _, ok := appearanceSlotTables[o.Slot]; !ok {
			t.Errorf("%s %d: unknown slot", o.Slot, o.ID)
		}
		k := [2]any{o.Slot, o.ID}
		if prev, dup := seen[k]; dup {
			t.Errorf("%s %d listed twice (%q, %q)", o.Slot, o.ID, prev, o.Name)
		}
		seen[k] = o.Name
		if o.Slot == "background" && o.Links != nil {
			t.Errorf("background %d: backdrops are global, Links must be nil", o.ID)
		}
		if o.Slot != "background" && len(o.Links) == 0 {
			t.Errorf("%s %d: no bloodline links", o.Slot, o.ID)
		}
		for _, l := range o.Links {
			if l[1] != appFemale && l[1] != appMale {
				t.Errorf("%s %d: gender %d", o.Slot, o.ID, l[1])
			}
			if l[0] < 1 || l[0] > 14 {
				t.Errorf("%s %d: bloodline %d", o.Slot, o.ID, l[0])
			}
		}
	}
}

// Every option withheld from bots must be one of the hidden links: a typo would withhold nothing.
func TestBotWithheldAreHiddenLinks(t *testing.T) {
	if len(botWithheldAppearance) != 19 {
		t.Errorf("botWithheldAppearance has %d keys, want 19", len(botWithheldAppearance))
	}
	for _, k := range botWithheldAppearance {
		if !npcWithheldSet[k] {
			t.Errorf("bot-withheld %+v is not a hidden option link", k)
		}
	}
}

func TestWithheldTiers(t *testing.T) {
	cases := []struct {
		bl, g      int64
		slot       string
		id         int64
		npcs, bots bool
	}{
		{blAmarr, appFemale, "accessory", 22, true, true},       // implant01
		{blAmarr, appFemale, "accessory", 32, true, true},       // implant11
		{blDeteis, appMale, "hair", 230, true, true},            // Deteis police helmet
		{blGallente, appMale, "costume", 81, true, true},        // Gallente male police uniform
		{blAmarr, appMale, "costume", 81, true, true},           // Amarr male police uniform
		{blGallente, appFemale, "costume", 81, true, false},     // Gallente female police uniform
		{blBrutor, appMale, "costume", 81, true, false},         // Brutor police uniform
		{blDeteis, appMale, "costume", 81, false, false},        // offered before the migration
		{blDeteis, appMale, "costume", 288, true, false},        // lautinant
		{blSebiestor, appMale, "accessory", 36, true, false},    // cyberimplant brushed bronze
		{blCivire, appFemale, "makeup", 77, true, false},        // Geen beams, newly linked
		{blDeteis, appFemale, "makeup", 77, false, false},       // Geen beams, replaces broken 51
		{blGallente, appFemale, "background", 84, true, true},   // police_concord
		{blDeteis, appMale, "background", 82, true, true},       // police_amarr
		{blBrutor, appMale, "background", 86, true, true},       // police_minmatar
		{blGallente, appFemale, "background", 10, false, false}, // Darkmetal
		{blAmarr, appMale, "accessory", 22, false, false},
		{blCivire, appFemale, "accessory", 1, true, false},
		{blCivire, appMale, "accessory", 1, false, false}, // implant01 is Amarr female only
	}
	for _, c := range cases {
		if got := IsWithheldFromNPCs(c.bl, c.g, c.slot, c.id); got != c.npcs {
			t.Errorf("IsWithheldFromNPCs(%d,%d,%s,%d) = %v, want %v", c.bl, c.g, c.slot, c.id, got, c.npcs)
		}
		if got := IsWithheldFromBots(c.bl, c.g, c.slot, c.id); got != c.bots {
			t.Errorf("IsWithheldFromBots(%d,%d,%s,%d) = %v, want %v", c.bl, c.g, c.slot, c.id, got, c.bots)
		}
	}
}

func TestHiddenImplant(t *testing.T) {
	cases := []struct {
		bl, g int64
		id    int64
		want  bool
	}{
		{blCivire, appFemale, 33, true},    // implant
		{blSebiestor, appFemale, 34, true}, // implant dark
		{blCivire, appMale, 35, true},      // cyberimplant
		{blSebiestor, appMale, 36, true},   // cyberimplant brushed bronze
		{blAmarr, appFemale, 22, true},     // implant01 (withheld from bots anyway)
		{blBrutor, appMale, 37, false},     // police accessory is not an implant
		{blSebiestor, appFemale, 7, false}, // Bone pierce
		{blCivire, appMale, 36, false},     // brushed bronze is Sebiestor only
	}
	for _, c := range cases {
		if got := IsHiddenImplant(c.bl, c.g, "accessory", c.id); got != c.want {
			t.Errorf("IsHiddenImplant(%d,%d,accessory,%d) = %v, want %v", c.bl, c.g, c.id, got, c.want)
		}
	}
	if len(hiddenImplantSet) != 17 {
		t.Errorf("hiddenImplantSet has %d links, want 17", len(hiddenImplantSet))
	}
}

func TestWithoutNPCWithheldKeepsOrder(t *testing.T) {
	ids := []int64{10, 82, 20, 86, 30}
	got := withoutNPCWithheld(blAmarr, appMale, "background", ids)
	want := []int64{10, 20, 30}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if ids[1] != 82 {
		t.Fatalf("input slice was modified: %v", ids)
	}
}
