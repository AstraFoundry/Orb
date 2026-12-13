package plugin

import "testing"

func TestVersionSatisfies(t *testing.T) {
	tests := []struct {
		version, expr string
		ok            bool
		bad           bool
	}{
		{"0.9.0", ">=0.9", true, false},
		{"0.8.9", ">=0.9", false, false},
		{"1.2.3", "^1.2.0", true, false},
		{"2.0.0", "^1.2.0", false, false},
		{"0.2.9", "^0.2.1", true, false},
		{"0.3.0", "^0.2.1", false, false},
		{"0.0.1", "^0.0.1", true, false},
		{"0.0.2", "^0.0.1", false, false},
		{"1.2.9", "~1.2.3", true, false},
		{"1.3.0", "~1.2.3", false, false},
		{"1.2.0", ">=1.0.0 <2.0.0", true, false},
		{"1.0.0", "*", true, false},
		{"1.0.0", ">=1.0.0 || <2.0.0", false, true},
		{"one", ">=1.0.0", false, true},
	}
	for _, test := range tests {
		t.Run(test.version+" "+test.expr, func(t *testing.T) {
			ok, err := versionSatisfies(test.version, test.expr)
			if test.bad {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil || ok != test.ok {
				t.Fatalf("ok=%v err=%v", ok, err)
			}
		})
	}
}
