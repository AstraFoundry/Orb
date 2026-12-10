#ifndef ORB_ENGINE_DARWIN_H
#define ORB_ENGINE_DARWIN_H

#include <stdint.h>

typedef struct orb_engine {
	int unused;
} orb_engine;

/* Opens the default input and output on one AVAudioEngine.
   voice_processing non-zero enables voice-processing I/O (the speaker
   output is the echo reference) and turns automatic gain off.
   On failure returns NULL and, when err_out is non-NULL, a malloc'd sentence. */
orb_engine *orb_engine_open(int voice_processing, char **err_out);

/* Wakes the capture loop and asks it to exit. The engine stays alive
   until orb_engine_shutdown. */
void orb_engine_request_stop(orb_engine *e);

/* Stops the device and frees e. The capture loop must already have returned. */
void orb_engine_shutdown(orb_engine *e);

/* Blocks until captured samples are queued, or the engine is stopping.
   Returns 1 when samples may be waiting, 0 when the engine is stopping. */
int orb_engine_wait(orb_engine *e);

/* Copies up to maxn mono float samples at the hardware rate. */
int orb_engine_read(orb_engine *e, float *dst, int maxn);

int orb_engine_input_rate(orb_engine *e);
int orb_engine_restarts(orb_engine *e);

/* Schedules 24 kHz mono float32 on the engine's player. Copies pcm. */
int orb_engine_play(orb_engine *e, const float *pcm, int n);

/* Sets the player volume in [0, 1]. Applies to audio already queued.
   Does not change voice-processing or echo cancellation. */
void orb_engine_set_gain(orb_engine *e, float gain);

/* Stops the player and drops queued buffers, then resumes the player. */
void orb_engine_flush(orb_engine *e);

/* Number of scheduled buffers not yet finished. */
int orb_engine_queued(orb_engine *e);

/* Copies the current user-facing problem, if any, into buf. Returns 1
   when a problem is set. */
int orb_engine_copy_problem(orb_engine *e, char *buf, int n);

/* AVAuthorizationStatus for the microphone: 0 not determined, 1 restricted,
   2 denied, 3 authorized. */
int orb_mic_status(void);

/* Blocks until the user answers the system prompt. Returns 1 if granted. */
int orb_mic_request(void);

#endif
