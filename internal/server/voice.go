package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net/http"
)

// transcriber is a model that can also turn speech into text.
type transcriber interface {
	Transcribe(ctx context.Context, wav []byte) (string, error)
}

// maxAudio is about three minutes of 16 kHz mono WAV.
const maxAudio = 6 << 20

// quietest is the loudness, as a root mean square of 16-bit samples, that
// some tenth of a second must reach to count as sound. Speech is well above it.
const quietest = 200

// audible reports whether a 16 kHz mono 16-bit WAV has more than silence in it.
func audible(wav []byte) bool {
	const header, window = 44, 1600 // samples
	for start := header; start+1 < len(wav); start += 2 * window {
		sum, n := 0.0, 0
		for i := start; i+1 < len(wav) && n < window; i, n = i+2, n+1 {
			v := float64(int16(binary.LittleEndian.Uint16(wav[i:])))
			sum += v * v
		}
		if math.Sqrt(sum/float64(n)) >= quietest {
			return true
		}
	}
	return false
}

// transcribe passes one recording to the model. The audio is held in memory
// only for the request and is never written anywhere.
func (s *Server) transcribe(w http.ResponseWriter, r *http.Request) {
	if s.speech == nil {
		fail(w, http.StatusNotImplemented, errors.New("this model can't transcribe"))
		return
	}
	if r.Header.Get("Content-Type") != "audio/wav" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("send WAV audio"))
		return
	}
	wav, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAudio))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, errors.New("that recording is too long"))
		return
	}
	if len(wav) < 44 || !bytes.HasPrefix(wav, []byte("RIFF")) {
		fail(w, http.StatusBadRequest, errors.New("that isn't a WAV recording"))
		return
	}
	// Asked to transcribe silence, a model invents words, so don't ask.
	if !audible(wav) {
		reply(w, map[string]string{"text": ""})
		return
	}
	text, err := s.speech.Transcribe(r.Context(), wav)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]string{"text": text})
}
