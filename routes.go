package main

import (
	"embed"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

//go:embed static/index.html static/style.css static/app.js
var staticFiles embed.FS

type TTSRequestInput struct {
	Text         string  `json:"text"`
	Voice        string  `json:"voice"`
	Speaker      string  `json:"speaker"`
	Speed        float64 `json:"speed"`
	OutputFormat string  `json:"outputFormat"`
}

func homeHandler(c *gin.Context) {
	html, err := staticFiles.ReadFile("static/index.html")
	if err != nil {
		log.Printf("Error reading index.html: %v", err)
		c.String(http.StatusInternalServerError, "Error reading index.html")
		return
	}
	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, string(html))
}

func voicesHandler(voices *Voices) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, voices)
	}
}

func writeWavStreamHttpHeaders(c *gin.Context, sampleRate int, channels int, bitsPerSample int) error {
	c.Header("Content-Type", "audio/wav")
	c.Header("Transfer-Encoding", "chunked")
	c.Header("Connection", "keep-alive")
	c.Writer.WriteHeader(http.StatusOK)

	header := generateWAVHeader(sampleRate, channels, bitsPerSample)
	if _, err := c.Writer.Write(header); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

func getTTSStrParameter(c *gin.Context, postValue string, key string, defaultValue string) string {
	value := postValue
	if value == "" {
		value = c.Query(key)
	}
	if value == "" {
		value = defaultValue
	}
	return value
}

func ttsGetStreamHandler(voices *Voices, r *TTSRequestsStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		ttsRequest, ok := r.startStream(c.Param("streamId"))
		if !ok {
			c.String(http.StatusNotFound, "Stream not found")
			return
		}
		defer close(ttsRequest.duration.ready)
		ttsRequest.duration.seconds = piperToAudioStream(c, ttsRequest.Request, voices)
	}
}

func streamDurationHandler(r *TTSRequestsStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		entry, ok := r.get(c.Param("streamId"))
		if !ok || entry.duration == nil || entry.Expires.Before(time.Now()) {
			c.String(http.StatusNotFound, "Stream not found")
			return
		}
		select {
		case <-c.Request.Context().Done():
			return
		case <-entry.duration.ready:
			if entry.duration.seconds <= 0 {
				c.Status(http.StatusNoContent)
				return
			}
			c.JSON(http.StatusOK, gin.H{"duration": entry.duration.seconds})
		}
	}
}

func ttsPostStreamHandler(r *TTSRequestsStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		streamId := uuid.New().String()

		ttsRequestInput, err := getTTSRequestInput(c)
		if err != nil {
			c.String(http.StatusBadRequest, "Invalid request")
			return
		}

		if ttsRequestInput.Text == "" {
			c.String(http.StatusBadRequest, "text query parameter is required")
			return
		}
		if ttsRequestInput.OutputFormat == "mp3" {
			c.String(http.StatusBadRequest, "outputFormat 'mp3' is not supported on stream endpoints")
			return
		}
		entry := TTSRequestStore{
			Request: ttsRequestInput,
			Expires: time.Now().Add(time.Duration(STREAM_EXPIRATION_MINUTES) * time.Minute),
		}
		r.set(streamId, entry)
		c.JSON(http.StatusOK, gin.H{
			"streamId": streamId,
			"expires":  entry.Expires,
		})
	}
}

func getTTSFloatParameter(c *gin.Context, postValue float64, key string, defaultValue float64) float64 {
	value := postValue
	if value == 0 {
		parsedValue, err := strconv.ParseFloat(c.Query(key), 64)
		if err == nil {
			value = parsedValue
		}
	}
	if value == 0 {
		value = defaultValue
	}
	return value
}

func getTTSRequestInput(c *gin.Context) (TTSRequestInput, error) {
	var ttsRequestInput TTSRequestInput

	if c.Request.Method == "POST" {
		if err := c.ShouldBindJSON(&ttsRequestInput); err != nil {
			return TTSRequestInput{}, err
		}
	}

	ttsRequestInput.Voice = getTTSStrParameter(c, ttsRequestInput.Voice, "voice", "en_US-amy-low")
	ttsRequestInput.Speaker = getTTSStrParameter(c, ttsRequestInput.Speaker, "speaker", "")
	ttsRequestInput.Speed = getTTSFloatParameter(c, ttsRequestInput.Speed, "speed", 1.0)
	ttsRequestInput.Text = getTTSStrParameter(c, ttsRequestInput.Text, "text", "")
	ttsRequestInput.OutputFormat = getTTSStrParameter(c, ttsRequestInput.OutputFormat, "outputFormat", "wav")

	return ttsRequestInput, nil
}

func piperToAudioStream(c *gin.Context, ttsRequestInput TTSRequestInput, voices *Voices) float64 {
	if ttsRequestInput.Text == "" {
		c.String(http.StatusBadRequest, "text query parameter is required")
		return 0
	}

	if ttsRequestInput.OutputFormat != "wav" && ttsRequestInput.OutputFormat != "mp3" {
		c.String(http.StatusBadRequest, "invalid outputFormat, must be 'wav' or 'mp3'")
		return 0
	}

	voice, err := getVoiceDetails(voices, ttsRequestInput.Voice)
	if err != nil {
		if _, ok := (*voices)[ttsRequestInput.Voice]; !ok {
			c.String(http.StatusBadRequest, "Voice not found")
			return 0
		}
		log.Printf("Failed to load voice %q: %v", ttsRequestInput.Voice, err)
		c.String(http.StatusInternalServerError, "Failed to load voice")
		return 0
	}
	speaker, ok := voice.SpeakerIdMap[ttsRequestInput.Speaker]
	if !ok {
		speaker = 0
	}

	if err := streamTTS(c, ttsRequestInput, speaker, voice.Audio.SampleRate); err != nil {
		log.Printf("Error streaming TTS: %v", err)
		if !c.Writer.Written() {
			c.String(http.StatusInternalServerError, "Error streaming TTS")
		}
		return 0
	}
	if ttsRequestInput.OutputFormat == "wav" {
		const headerBytes, bytesPerSample = 44, 2
		return float64(c.Writer.Size()-headerBytes) / float64(bytesPerSample*voice.Audio.SampleRate)
	}
	return 0
}

func ttsHandler(voices *Voices) gin.HandlerFunc {
	return func(c *gin.Context) {
		ttsRequestInput, err := getTTSRequestInput(c)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request, JSON body required"})
			return
		}
		piperToAudioStream(c, ttsRequestInput, voices)
	}
}
