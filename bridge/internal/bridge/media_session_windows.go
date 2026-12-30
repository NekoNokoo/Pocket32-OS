package bridge

import (
	"context"
	"errors"
	"pocket32.local/pocket32/bridge/internal/language"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"
)

type windowsMedia struct {
	actions   []ActionInfo
	mu        sync.Mutex
	preferred string
	metadata  bool
	pending   bool
	requested time.Time
	session   *MediaSession
	volume    metricValue
	coverTime time.Time
}

func (h *windowsHost) mediaActions() []ActionInfo { return h.media.actions }
func (h *windowsHost) configureMedia(preferred string, metadata bool) {
	m := &h.media
	m.mu.Lock()
	defer m.mu.Unlock()
	if preferred != m.preferred || metadata != m.metadata {
		m.preferred, m.metadata = preferred, metadata
		m.session = nil
		m.requested = time.Time{}
	}
}

// One outstanding sample across all peers. A slow or stalled media provider
// cannot block websocket handling or cause a queue of pending COM requests.
func (h *windowsHost) sampleMedia(now time.Time) (*MediaSession, metricValue) {
	m := &h.media
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.pending && now.Sub(m.requested) >= 900*time.Millisecond {
		m.pending = true
		m.requested = now
		go m.poll(m.preferred, m.metadata, m.session, m.coverTime)
	}
	if now.Sub(m.requested) > 5*time.Second {
		return nil, metricValue{}
	}
	return m.session, m.volume
}

func (m *windowsMedia) poll(preferred string, metadata bool, previous *MediaSession, coverTime time.Time) {
	var session *MediaSession
	var volume metricValue
	withMediaApartment(func() {
		volume = mediaVolume(nil)
		if metadata {
			selected := activeSession(preferred)
			defer selected.release()
			if selected != nil {
				session, coverTime = readMedia(selected, previous, coverTime)
			}
		}
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending = false
	if preferred == m.preferred && metadata == m.metadata {
		m.session, m.volume, m.coverTime = session, volume, coverTime
	}
}

func mediaIsPlaying(session *mediaCOM) *bool {
	info := session.object(9)
	defer info.release()
	var status int32
	if !info.call(7, uintptr(unsafe.Pointer(&status))) || status < 2 || status == 3 {
		return nil
	}
	playing := status == 4
	return &playing
}

func sessionScore(session *mediaCOM, preferred string) int {
	score := 0
	if playing := mediaIsPlaying(session); playing != nil && *playing {
		score++
	}
	if preferred != "" && strings.Contains(strings.ToLower(session.label(6)), strings.ToLower(preferred)) {
		score += 2
	}
	return score
}

func activeSession(preferred string) *mediaCOM {
	factory := mediaFactory("Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager", &sessionStatics)
	defer factory.release()
	manager := factory.object(6).awaitObject()
	defer manager.release()
	best := manager.object(6) // Windows' current session wins ties
	score := -1
	if best != nil {
		score = sessionScore(best, preferred)
		if score == 3 || preferred == "" && score == 1 {
			return best
		}
	}
	list := manager.object(7)
	defer list.release()
	var count uint32
	if list.call(7, uintptr(unsafe.Pointer(&count))) {
		for i := uint32(0); i < min(count, 64); i++ {
			candidate := list.object(6, uintptr(i))
			if candidate == nil {
				continue
			}
			if rank := sessionScore(candidate, preferred); rank > score {
				best.release()
				best, score = candidate, rank
			} else {
				candidate.release()
			}
		}
	}
	return best
}

func mediaTimeline(session *mediaCOM, playing *bool) (start, end, pos int64, ok bool) {
	line := session.object(8)
	defer line.release()
	if !line.call(6, uintptr(unsafe.Pointer(&start))) || !line.call(7, uintptr(unsafe.Pointer(&end))) || !line.call(10, uintptr(unsafe.Pointer(&pos))) || end <= start || start < 0 || end > 365*24*3600*ticksPerSecond {
		return 0, 0, 0, false
	}
	var timestamp int64
	if playing != nil && *playing && line.call(11, uintptr(unsafe.Pointer(&timestamp))) && timestamp > 116444736000000000 {
		// WinRT DateTime counts 100 ns units since 1601.
		updated := time.Unix(timestamp/ticksPerSecond-11644473600, timestamp%ticksPerSecond*100)
		info := session.object(9)
		defer info.release()
		rateRef := info.object(10)
		defer rateRef.release()
		rate := 1.0
		rateRef.call(6, uintptr(unsafe.Pointer(&rate)))
		pos = mediaTicks(pos, start, end, updated, time.Now(), rate)
	}
	return start, end, max(start, min(end, pos)), true
}

func readMedia(session *mediaCOM, previous *MediaSession, coverTime time.Time) (*MediaSession, time.Time) {
	m := &MediaSession{Source: session.label(6), Playing: mediaIsPlaying(session)}
	if start, end, pos, ok := mediaTimeline(session, m.Playing); ok {
		duration := (end - start) / ticksPerSecond
		position := (pos - start) / ticksPerSecond
		if duration > 0 {
			m.Position, m.Duration = &position, &duration
		}
	}
	properties := session.object(7).awaitObject()
	defer properties.release()
	m.Title, m.Artist, m.Album = properties.label(6), properties.label(9), properties.label(10)
	if previous != nil && previous.Source == m.Source && previous.Title == m.Title && previous.Artist == m.Artist && previous.Album == m.Album && time.Since(coverTime) < 30*time.Second && previous.CoverID != "" {
		m.CoverID, m.Cover = previous.CoverID, previous.Cover
	} else {
		m.CoverID, m.Cover = mediaThumbnail(properties)
		coverTime = time.Now()
	}
	return m, coverTime
}

var errNoMedia = errors.New(language.T("медиакоманда недоступна"))

func (h *windowsHost) runMedia(ctx context.Context, command string) error {
	h.media.mu.Lock()
	preferred := h.media.preferred
	h.media.mu.Unlock()
	if command == "volume_up" || command == "volume_down" || command == "mute" {
		return dispatchWindowsMedia(command, h.sendMediaInput)
	}
	fallback := false
	err := errNoMedia
	available := withMediaApartment(func() {
		if value, set := strings.CutPrefix(command, "volume."); set {
			level, e := strconv.Atoi(value)
			if e == nil && mediaVolume(&level).ok {
				err = nil
			}
			return
		}
		selected := activeSession(preferred)
		defer selected.release()
		if ctx.Err() != nil {
			return
		}
		if selected == nil {
			fallback = true
			return
		}
		var op *mediaCOM
		switch command {
		case "play":
			op = selected.object(10)
		case "pause":
			op = selected.object(11)
		case "next":
			op = selected.object(16)
		case "previous":
			op = selected.object(17)
		case "play_pause":
			op = selected.object(20)
		case "forward", "backward":
			start, end, pos, ok := mediaTimeline(selected, mediaIsPlaying(selected))
			if !ok {
				return
			}
			delta := int64(10 * ticksPerSecond)
			if command == "backward" {
				delta = -delta
			}
			op = selected.object(24, uintptr(max(start, min(end, pos+delta))))
		default:
			return
		}
		var accepted byte
		if op == nil {
			fallback = true
			return
		}
		if op.await(unsafe.Pointer(&accepted)) {
			if accepted != 0 {
				err = nil
			} else {
				fallback = true
			}
		}
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if (!available || fallback) && windowsMediaVirtualKey(command) != 0 {
		return dispatchWindowsMedia(command, h.sendMediaInput)
	}
	return err
}
