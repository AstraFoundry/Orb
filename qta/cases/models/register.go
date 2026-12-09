package models

import "orb.local/qta/catalog"

func init() {
	add("models.hearing-and-kokoro-from-models-dir", "TestHearingAndKokoroFromModelsDir")
	add("models.hearing-and-kokoro-from-data-dir", "TestHearingAndKokoroFromDataDir")
	add("models.models-dir-wins", "TestModelsDirWinsOverDataDir")
	add("models.kokoro-missing-voices", "TestKokoroMissingVoicesBin")
}

func add(id, test string) {
	catalog.Register(catalog.Case{
		ID:         id,
		TimeoutMin: 1,
		Priority:   catalog.High,
		Status:     catalog.Ready,
		Tags:       []catalog.Tag{catalog.Models, catalog.Hermetic},
		Test:       test,
		Dir:        "cases/models",
	})
}
