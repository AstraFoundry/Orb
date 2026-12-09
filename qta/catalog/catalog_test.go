package catalog

import "testing"

func TestValidateAcceptsALegalCase(t *testing.T) {
	reset()
	Register(legalCase("hearing.enders"))

	if err := Validate(All()); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejectsDuplicateIDs(t *testing.T) {
	reset()
	Register(legalCase("hearing.enders"))
	Register(legalCase("hearing.enders"))

	err := Validate(All())
	if err == nil {
		t.Fatal("duplicate id was accepted")
	}
}

func TestValidateRejectsBadShape(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Case)
	}{
		{name: "zero timeout", edit: func(c *Case) { c.TimeoutMin = 0 }},
		{name: "no surface", edit: func(c *Case) { c.Tags = []Tag{Hermetic} }},
		{name: "two surfaces", edit: func(c *Case) { c.Tags = []Tag{Hearing, Models, Hermetic} }},
		{name: "no layer", edit: func(c *Case) { c.Tags = []Tag{Hearing} }},
		{name: "both layers", edit: func(c *Case) { c.Tags = []Tag{Hearing, Hermetic, Live} }},
		{name: "unknown tag", edit: func(c *Case) { c.Tags = []Tag{Hearing, Hermetic, Tag("Widget")} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := legalCase("hearing.enders")
			tc.edit(&c)
			if err := Validate([]Case{c}); err == nil {
				t.Fatalf("%s was accepted", tc.name)
			}
		})
	}
}

func legalCase(id string) Case {
	return Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   High,
		Status:     Ready,
		Tags:       []Tag{Hearing, Hermetic},
		Test:       "TestChineseSentenceEnders",
		Dir:        "cases/hearing",
	}
}
