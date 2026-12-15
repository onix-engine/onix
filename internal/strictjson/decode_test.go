package strictjson

import "testing"

func TestConfigurationValue(t *testing.T) {
	type config struct {
		Count int `json:"count"`
	}
	for _, raw := range []string{"", "  ", "null", " null\n", `{"other":1}`, `{} {}`, `{} null`, `{} trailing`} {
		if _, err := Read[config]([]byte(raw)); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	value := config{Count: 4}
	if err := Decode([]byte("{}\n"), &value); err != nil || value.Count != 4 {
		t.Fatal(value, err)
	}
}
