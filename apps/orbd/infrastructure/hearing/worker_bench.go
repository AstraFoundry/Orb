//go:build linux && orbbench && orbqta

package hearing

import (
	"context"

	"orb.local/orbd/infrastructure/asr"
)

// QTAActivity lets Linux use the same Silero settings via the existing
// sherpa-onnx Python bridge. The production stream owns the turn, previews,
// vocabulary, cancellation and final decoding.
type QTAActivity = activity

func QTAWorkerEar(worker *asr.Engine, makeVAD func() QTAActivity) *Ear {
	return &Ear{engine: worker, decoder: worker, newActivity: makeVAD}
}

// QTACloudEar uses the production resolver, turn state and HTTP decoder.
// Only the platform-specific local voice detector comes from the fixture.
func QTACloudEar(target CloudTarget, makeVAD func() QTAActivity) *Ear {
	return &Ear{ResolveCloud: func(context.Context) (CloudTarget, bool) { return target, true }, newActivity: makeVAD}
}

// QTATranscribe uses the same endpoint and audio validation as a live stream.
func QTATranscribe(ctx context.Context, target CloudTarget, samples []float32) (string, error) {
	return (&cloudDecoder{target: target}).Decode(ctx, samples, "", nil)
}
