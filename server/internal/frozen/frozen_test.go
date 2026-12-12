package frozen

import "testing"

func TestRoundTrip(t *testing.T) {
	raw := Encode(map[string]bool{Name: true}, []string{"左手缺指"})
	s := Parse(raw)
	if !s.Locked(Name) || len(s.Facts) != 1 || s.Facts[0] != "左手缺指" {
		t.Fatalf("%#v raw=%s", s, raw)
	}
}
