//go:build darwin

#import "engine_darwin.h"

#import <AVFoundation/AVFoundation.h>
#import <fcntl.h>
#import <pthread.h>
#import <stdatomic.h>
#import <stdlib.h>
#import <string.h>
#import <unistd.h>

// Lock-free single-producer single-consumer ring of mono float samples.
// The audio thread only advances w. The capture loop only advances r.
enum { kRingCap = 65536 };

typedef struct {
	float samples[kRingCap];
	_Atomic uint32_t w;
	_Atomic uint32_t r;
} orb_ring;

static void ring_write(orb_ring *r, const float *src, uint32_t n) {
	if (n == 0) {
		return;
	}
	if (n >= kRingCap) {
		src += n - (kRingCap - 1);
		n = kRingCap - 1;
	}
	uint32_t w = atomic_load_explicit(&r->w, memory_order_relaxed);
	uint32_t rd = atomic_load_explicit(&r->r, memory_order_acquire);
	uint32_t used = w - rd;
	uint32_t free = (kRingCap - 1) - used;
	if (n > free) {
		src += n - free;
		n = free;
	}
	if (n == 0) {
		return;
	}
	uint32_t idx = w & (kRingCap - 1);
	uint32_t first = kRingCap - idx;
	if (first > n) {
		first = n;
	}
	memcpy(r->samples + idx, src, first * sizeof(float));
	if (n > first) {
		memcpy(r->samples, src + first, (n - first) * sizeof(float));
	}
	atomic_store_explicit(&r->w, w + n, memory_order_release);
}

static int ring_read(orb_ring *r, float *dst, int maxn) {
	uint32_t rd = atomic_load_explicit(&r->r, memory_order_relaxed);
	uint32_t w = atomic_load_explicit(&r->w, memory_order_acquire);
	uint32_t used = w - rd;
	if (used >= kRingCap || maxn <= 0) {
		return 0;
	}
	if ((int)used > maxn) {
		used = (uint32_t)maxn;
	}
	if (used == 0) {
		return 0;
	}
	uint32_t idx = rd & (kRingCap - 1);
	uint32_t first = kRingCap - idx;
	if (first > used) {
		first = used;
	}
	memcpy(dst, r->samples + idx, first * sizeof(float));
	if (used > first) {
		memcpy(dst + first, r->samples, (used - first) * sizeof(float));
	}
	atomic_store_explicit(&r->r, rd + used, memory_order_release);
	return (int)used;
}

@interface OrbEngine : NSObject {
	AVAudioEngine *_engine;
	AVAudioPlayerNode *_player;
	AVAudioFormat *_playFormat;
	id _observer;
	dispatch_queue_t _queue;
	orb_ring _ring;
	int _wakeR;
	int _wakeW;
	_Atomic int _inputRate;
	_Atomic int _restarts;
	_Atomic int _closed;
	int _voiceProcessing;
	_Atomic uint64_t _playGen;
	_Atomic int32_t _queued;
	pthread_mutex_t _problemMu;
	char _problem[512];
	int _tapInstalled;
	float *_scratch;
	int _scratchCap;
	int _tornDown;
}
- (BOOL)startWithVoiceProcessing:(int)vp error:(NSString **)errOut;
- (void)requestStop;
- (void)shutdown;
- (int)waitForAudio;
@end

@implementation OrbEngine

- (instancetype)init {
	self = [super init];
	if (self == nil) {
		return nil;
	}
	_wakeR = -1;
	_wakeW = -1;
	_scratchCap = 8192;
	_scratch = calloc((size_t)_scratchCap, sizeof(float));
	pthread_mutex_init(&_problemMu, NULL);
	return self;
}

- (void)dealloc {
	[self shutdown];
	pthread_mutex_destroy(&_problemMu);
	free(_scratch);
	if (_queue != NULL) {
		// dispatch_release is unavailable when queues are Objective-C objects.
		[_queue release];
		_queue = NULL;
	}
	[_engine release];
	[_player release];
	[_playFormat release];
	[_observer release];
	[super dealloc];
}

- (void)setProblem:(const char *)s {
	if (s == NULL) {
		s = "";
	}
	pthread_mutex_lock(&_problemMu);
	strncpy(_problem, s, sizeof(_problem) - 1);
	_problem[sizeof(_problem) - 1] = 0;
	pthread_mutex_unlock(&_problemMu);
}

- (void)copyProblem:(char *)buf n:(int)n {
	if (buf == NULL || n <= 0) {
		return;
	}
	pthread_mutex_lock(&_problemMu);
	strncpy(buf, _problem, (size_t)n - 1);
	buf[n - 1] = 0;
	pthread_mutex_unlock(&_problemMu);
}

- (BOOL)installTap {
	AVAudioInputNode *input = _engine.inputNode;
	AVAudioFormat *fmt = [input outputFormatForBus:0];
	if (fmt.sampleRate < 1 || fmt.channelCount < 1) {
		[self setProblem:"The microphone is not available."];
		return NO;
	}
	atomic_store(&_inputRate, (int)fmt.sampleRate);
	AVAudioFrameCount frames = (AVAudioFrameCount)(fmt.sampleRate * 0.02);
	if (frames < 256) {
		frames = 256;
	}
	__unsafe_unretained OrbEngine *raw = self;
	[input installTapOnBus:0 bufferSize:frames format:fmt block:^(AVAudioPCMBuffer *buffer, AVAudioTime *when) {
		[raw consumeBuffer:buffer];
	}];
	_tapInstalled = 1;
	return YES;
}

- (void)consumeBuffer:(AVAudioPCMBuffer *)buffer {
	if (atomic_load(&_closed) || buffer == nil) {
		return;
	}
	int n = (int)buffer.frameLength;
	int ch = (int)buffer.format.channelCount;
	if (n <= 0 || ch <= 0 || _scratch == NULL) {
		return;
	}
	int offset = 0;
	while (offset < n) {
		int take = n - offset;
		if (take > _scratchCap) {
			take = _scratchCap;
		}
		if (buffer.floatChannelData != NULL) {
			for (int i = 0; i < take; i++) {
				float s = 0;
				for (int c = 0; c < ch; c++) {
					s += buffer.floatChannelData[c][offset + i];
				}
				_scratch[i] = s / (float)ch;
			}
		} else if (buffer.int16ChannelData != NULL) {
			for (int i = 0; i < take; i++) {
				float s = 0;
				for (int c = 0; c < ch; c++) {
					s += (float)buffer.int16ChannelData[c][offset + i] / 32768.0f;
				}
				_scratch[i] = s / (float)ch;
			}
		} else {
			const AudioBufferList *abl = buffer.audioBufferList;
			if (abl == NULL || abl->mNumberBuffers < 1 || abl->mBuffers[0].mData == NULL) {
				return;
			}
			float *inter = (float *)abl->mBuffers[0].mData;
			for (int i = 0; i < take; i++) {
				float s = 0;
				for (int c = 0; c < ch; c++) {
					s += inter[(offset + i) * ch + c];
				}
				_scratch[i] = s / (float)ch;
			}
		}
		ring_write(&_ring, _scratch, (uint32_t)take);
		offset += take;
	}
	char b = 1;
	if (_wakeW >= 0) {
		ssize_t wr = write(_wakeW, &b, 1);
		(void)wr;
	}
}

- (void)setProblemIfEmpty:(const char *)s {
	pthread_mutex_lock(&_problemMu);
	if (_problem[0] == 0 && s != NULL) {
		strncpy(_problem, s, sizeof(_problem) - 1);
		_problem[sizeof(_problem) - 1] = 0;
	}
	pthread_mutex_unlock(&_problemMu);
}

// Voice processing requires the output node's input rate to match the
// microphone. Connecting the 24 kHz player can pull the speaker side to a
// different device rate (44100 here) and then start fails.
- (void)matchOutputToInput {
	AVAudioFormat *inFmt = [_engine.inputNode outputFormatForBus:0];
	if (inFmt.sampleRate < 1 || _engine.outputNode == nil) {
		return;
	}
	AVAudioChannelCount ch = [_engine.outputNode inputFormatForBus:0].channelCount;
	if (ch < 1) {
		ch = 2;
	}
	AVAudioFormat *matched = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:inFmt.sampleRate
										  channels:ch];
	if (matched == nil) {
		return;
	}
	[_engine connect:_engine.mainMixerNode to:_engine.outputNode format:matched];
	[matched release];
}

- (BOOL)applyVoiceProcessing {
	NSError *err = nil;
	if (![_engine.inputNode setVoiceProcessingEnabled:YES error:&err]) {
		NSLog(@"orb audio voice processing: %@", err);
		return NO;
	}
	// Automatic gain rides the level and fights the recognizer. Leave it off.
	_engine.inputNode.voiceProcessingAGCEnabled = NO;
	if (@available(macOS 14.0, *)) {
		// Minimum ducking, advanced ducking off: other apps keep their volume.
		AVAudioVoiceProcessingOtherAudioDuckingConfiguration cfg;
		cfg.enableAdvancedDucking = NO;
		cfg.duckingLevel = AVAudioVoiceProcessingOtherAudioDuckingLevelMin;
		_engine.inputNode.voiceProcessingOtherAudioDuckingConfiguration = cfg;
	}
	return YES;
}

- (void)watchConfig {
	__unsafe_unretained OrbEngine *raw = self;
	id token = [[NSNotificationCenter defaultCenter]
		addObserverForName:AVAudioEngineConfigurationChangeNotification
			    object:_engine
			     queue:nil
			usingBlock:^(NSNotification *note) {
				dispatch_async(raw->_queue, ^{
					[raw handleConfigChange];
				});
			}];
	_observer = [token retain];
}

- (void)handleConfigChange {
	if (atomic_load(&_closed) || _engine == nil) {
		return;
	}
	atomic_fetch_add(&_restarts, 1);
	if (_tapInstalled) {
		[_engine.inputNode removeTapOnBus:0];
		_tapInstalled = 0;
	}
	if (_voiceProcessing && ![self applyVoiceProcessing]) {
		[self setProblem:"The audio device changed and Orb could not reopen the microphone."];
		return;
	}
	[self matchOutputToInput];
	if (![self installTap]) {
		[self setProblemIfEmpty:"The audio device changed and Orb could not reopen the microphone."];
		return;
	}
	NSError *err = nil;
	if (![_engine startAndReturnError:&err]) {
		[self setProblem:"The audio device changed and Orb could not reopen the microphone."];
		return;
	}
	[_player play];
	[self setProblem:""];
}

- (BOOL)startWithVoiceProcessing:(int)vp error:(NSString **)errOut {
	_voiceProcessing = vp ? 1 : 0;
	int fds[2];
	if (pipe(fds) != 0) {
		if (errOut != NULL) {
			*errOut = @"Orb could not open the microphone.";
		}
		return NO;
	}
	_wakeR = fds[0];
	_wakeW = fds[1];
	int flags = fcntl(_wakeW, F_GETFL, 0);
	fcntl(_wakeW, F_SETFL, flags | O_NONBLOCK);

	_queue = dispatch_queue_create("si.astrafoundry.orb.audio", DISPATCH_QUEUE_SERIAL);
	_engine = [[AVAudioEngine alloc] init];
	_engine.autoShutdownEnabled = NO;
	_player = [[AVAudioPlayerNode alloc] init];
	[_engine attachNode:_player];
	_playFormat = [[AVAudioFormat alloc] initWithCommonFormat:AVAudioPCMFormatFloat32
							 sampleRate:24000
							   channels:1
							interleaved:NO];
	[_engine connect:_player to:_engine.mainMixerNode format:_playFormat];

	if (_voiceProcessing && ![self applyVoiceProcessing]) {
		if (errOut != NULL) {
			*errOut = @"Orb could not open the microphone.";
		}
		return NO;
	}
	[self matchOutputToInput];
	if (![self installTap]) {
		if (errOut != NULL) {
			*errOut = @"The microphone is not available.";
		}
		return NO;
	}
	NSError *err = nil;
	if (![_engine startAndReturnError:&err]) {
		NSLog(@"orb audio start: %@", err);
		if (errOut != NULL) {
			*errOut = @"Orb could not open the microphone.";
		}
		return NO;
	}
	[_player play];
	[self watchConfig];
	return YES;
}

- (void)schedulePCM:(const float *)pcm n:(int)n {
	if (atomic_load(&_closed) || n <= 0 || _player == nil || _playFormat == nil) {
		return;
	}
	AVAudioPCMBuffer *buf = [[AVAudioPCMBuffer alloc] initWithPCMFormat:_playFormat
							       frameCapacity:(AVAudioFrameCount)n];
	if (buf == nil || buf.floatChannelData == NULL || buf.floatChannelData[0] == NULL) {
		[buf release];
		return;
	}
	buf.frameLength = (AVAudioFrameCount)n;
	memcpy(buf.floatChannelData[0], pcm, (size_t)n * sizeof(float));
	uint64_t gen = atomic_load(&_playGen);
	atomic_fetch_add(&_queued, 1);
	__unsafe_unretained OrbEngine *raw = self;
	[_player scheduleBuffer:buf
		   completionHandler:^{
			   for (;;) {
				   if (atomic_load(&raw->_playGen) != gen) {
					   return;
				   }
				   int32_t cur = atomic_load(&raw->_queued);
				   if (cur <= 0) {
					   return;
				   }
				   if (atomic_compare_exchange_weak(&raw->_queued, &cur, cur - 1)) {
					   return;
				   }
			   }
		   }];
	[buf release];
	if (!_player.playing) {
		[_player play];
	}
}

- (void)flushPlayback {
	atomic_fetch_add(&_playGen, 1);
	atomic_store(&_queued, 0);
	if (_player == nil) {
		return;
	}
	// stop drops every scheduled buffer. The current render quantum is the
	// one buffer that can still be sounding.
	[_player stop];
	if (!atomic_load(&_closed) && _engine != nil && _engine.running) {
		[_player play];
	}
}

- (void)playOnQueue:(const float *)pcm n:(int)n {
	if (_queue == NULL) {
		[self schedulePCM:pcm n:n];
		return;
	}
	dispatch_sync(_queue, ^{
		[self schedulePCM:pcm n:n];
	});
}

- (void)flushOnQueue {
	if (_queue == NULL) {
		[self flushPlayback];
		return;
	}
	dispatch_sync(_queue, ^{
		[self flushPlayback];
	});
}

- (void)setGainOnQueue:(float)gain {
	if (gain < 0.f) {
		gain = 0.f;
	} else if (gain > 1.f) {
		gain = 1.f;
	}
	void (^apply)(void) = ^{
		if (_player != nil) {
			_player.volume = gain;
		}
	};
	if (_queue == NULL) {
		apply();
		return;
	}
	dispatch_sync(_queue, apply);
}

- (void)requestStop {
	atomic_store(&_closed, 1);
	if (_wakeW >= 0) {
		char b = 1;
		ssize_t wr = write(_wakeW, &b, 1);
		(void)wr;
	}
}

- (int)waitForAudio {
	if (atomic_load(&_closed) || _wakeR < 0) {
		return 0;
	}
	char buf[256];
	ssize_t n = read(_wakeR, buf, sizeof(buf));
	if (atomic_load(&_closed) || n <= 0) {
		return 0;
	}
	return 1;
}

- (void)tearDownAudio {
	if (_tornDown) {
		return;
	}
	_tornDown = 1;
	if (_observer != nil) {
		[[NSNotificationCenter defaultCenter] removeObserver:_observer];
	}
	if (_engine != nil && _tapInstalled) {
		[_engine.inputNode removeTapOnBus:0];
		_tapInstalled = 0;
	}
	if (_player != nil) {
		[_player stop];
	}
	if (_engine != nil) {
		[_engine stop];
	}
}

- (void)shutdown {
	if (atomic_exchange(&_closed, 1) == 1 && _tornDown) {
		return;
	}
	atomic_store(&_closed, 1);
	if (_wakeW >= 0) {
		char b = 1;
		ssize_t wr = write(_wakeW, &b, 1);
		(void)wr;
		close(_wakeW);
		_wakeW = -1;
	}
	if (_queue != NULL) {
		dispatch_sync(_queue, ^{
			[self tearDownAudio];
		});
	} else {
		[self tearDownAudio];
	}
	if (_wakeR >= 0) {
		close(_wakeR);
		_wakeR = -1;
	}
}

- (int)readSamples:(float *)dst maxn:(int)maxn {
	return ring_read(&_ring, dst, maxn);
}

- (int)inputRate {
	return atomic_load(&_inputRate);
}

- (int)restarts {
	return atomic_load(&_restarts);
}

- (int)queued {
	int32_t q = atomic_load(&_queued);
	if (q < 0) {
		return 0;
	}
	return (int)q;
}

@end

static OrbEngine *asEngine(orb_engine *e) { return (__bridge OrbEngine *)e; }

orb_engine *orb_engine_open(int voice_processing, char **err_out) {
	@autoreleasepool {
		OrbEngine *obj = [[OrbEngine alloc] init];
		NSString *err = nil;
		if (![obj startWithVoiceProcessing:voice_processing error:&err]) {
			if (err_out != NULL) {
				const char *msg = err.UTF8String != NULL ? err.UTF8String : "Orb could not open the microphone.";
				*err_out = strdup(msg);
			}
			[obj release];
			return NULL;
		}
		return (__bridge orb_engine *)obj;
	}
}

void orb_engine_request_stop(orb_engine *e) {
	if (e == NULL) {
		return;
	}
	[asEngine(e) requestStop];
}

void orb_engine_shutdown(orb_engine *e) {
	if (e == NULL) {
		return;
	}
	@autoreleasepool {
		OrbEngine *obj = asEngine(e);
		[obj shutdown];
		[obj release];
	}
}

int orb_engine_wait(orb_engine *e) {
	if (e == NULL) {
		return 0;
	}
	return [asEngine(e) waitForAudio];
}

int orb_engine_read(orb_engine *e, float *dst, int maxn) {
	if (e == NULL) {
		return 0;
	}
	return [asEngine(e) readSamples:dst maxn:maxn];
}

int orb_engine_input_rate(orb_engine *e) {
	if (e == NULL) {
		return 0;
	}
	return [asEngine(e) inputRate];
}

int orb_engine_restarts(orb_engine *e) {
	if (e == NULL) {
		return 0;
	}
	return [asEngine(e) restarts];
}

int orb_engine_play(orb_engine *e, const float *pcm, int n) {
	if (e == NULL) {
		return -1;
	}
	@autoreleasepool {
		[asEngine(e) playOnQueue:pcm n:n];
	}
	return 0;
}

void orb_engine_set_gain(orb_engine *e, float gain) {
	if (e == NULL) {
		return;
	}
	@autoreleasepool {
		[asEngine(e) setGainOnQueue:gain];
	}
}

void orb_engine_flush(orb_engine *e) {
	if (e == NULL) {
		return;
	}
	@autoreleasepool {
		[asEngine(e) flushOnQueue];
	}
}

int orb_engine_queued(orb_engine *e) {
	if (e == NULL) {
		return 0;
	}
	return [asEngine(e) queued];
}

int orb_engine_copy_problem(orb_engine *e, char *buf, int n) {
	if (e == NULL || buf == NULL || n <= 0) {
		return 0;
	}
	@autoreleasepool {
		[asEngine(e) copyProblem:buf n:n];
	}
	return buf[0] != 0;
}

int orb_mic_status(void) {
	@autoreleasepool {
		return (int)[AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
	}
}

int orb_mic_request(void) {
	@autoreleasepool {
		AVAuthorizationStatus st = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
		if (st == AVAuthorizationStatusAuthorized) {
			return 1;
		}
		if (st == AVAuthorizationStatusDenied || st == AVAuthorizationStatusRestricted) {
			return 0;
		}
		if ([NSThread isMainThread]) {
			__block int granted = 0;
			__block int done = 0;
			[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio
					  completionHandler:^(BOOL ok) {
						  granted = ok ? 1 : 0;
						  done = 1;
					  }];
			while (!done) {
				[[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode
							 beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.05]];
			}
			return granted;
		}
		__block int granted = 0;
		__block int done = 0;
		pthread_mutex_t *mu = calloc(1, sizeof(pthread_mutex_t));
		pthread_cond_t *cv = calloc(1, sizeof(pthread_cond_t));
		if (mu == NULL || cv == NULL) {
			free(mu);
			free(cv);
			return 0;
		}
		pthread_mutex_init(mu, NULL);
		pthread_cond_init(cv, NULL);
		dispatch_async(dispatch_get_main_queue(), ^{
			[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio
					  completionHandler:^(BOOL ok) {
						  pthread_mutex_lock(mu);
						  granted = ok ? 1 : 0;
						  done = 1;
						  pthread_cond_signal(cv);
						  pthread_mutex_unlock(mu);
					  }];
		});
		pthread_mutex_lock(mu);
		while (!done) {
			pthread_cond_wait(cv, mu);
		}
		pthread_mutex_unlock(mu);
		pthread_cond_destroy(cv);
		pthread_mutex_destroy(mu);
		free(cv);
		free(mu);
		return granted;
	}
}
