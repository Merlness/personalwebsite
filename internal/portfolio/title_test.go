package portfolio

import "testing"

func TestTitle(t *testing.T) {
	for name, want := range map[string]string{"RoadTrip2020": "Road Trip 2020", "Alaska": "Alaska", "NewMexico": "New Mexico"} {
		if got := (Category{Name: name}).Title(); got != want {
			t.Errorf("%s: title %q, want %q", name, got, want)
		}
	}
}
