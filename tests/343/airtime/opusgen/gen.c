/* gen.c — encode a test signal into Opus frames for #343 receive-path debugging.
   48 kHz mono, 20 ms frames, 32 kb/s VOIP (same as openmanetd comms). Output: [u16 len BE][bytes]... */
#include <opus/opus.h>
#include <math.h>
#include <stdio.h>
#include <stdint.h>
#include <stdlib.h>
int main(int argc, char **argv) {
	int secs = argc > 1 ? atoi(argv[1]) : 6, err;
	OpusEncoder *e = opus_encoder_create(48000, 1, OPUS_APPLICATION_VOIP, &err);
	if (err != OPUS_OK) return 1;
	opus_encoder_ctl(e, OPUS_SET_BITRATE(32000));
	FILE *f = fopen("tone.opk", "wb");
	opus_int16 pcm[960]; unsigned char out[1500]; long n = 0;
	for (int fr = 0; fr < secs * 50; fr++) {
		for (int i = 0; i < 960; i++, n++) {
			double t = n / 48000.0;
			/* 0.5 s beep at 1 kHz, 0.5 s beep at 600 Hz, alternating: easy to hear */
			double fq = ((long)(t * 2) % 2) ? 600.0 : 1000.0;
			pcm[i] = (opus_int16)(0.4 * 32767 * sin(2 * M_PI * fq * t));
		}
		int len = opus_encode(e, pcm, 960, out, sizeof out);
		if (len < 0) return 2;
		uint8_t h[2] = {len >> 8, len & 0xff};
		fwrite(h, 1, 2, f); fwrite(out, 1, len, f);
	}
	fclose(f); opus_encoder_destroy(e);
	printf("frames=%d\n", secs * 50);
	return 0;
}
