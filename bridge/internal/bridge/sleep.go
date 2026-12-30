package bridge

import (
	"pocket32.local/pocket32/bridge/internal/language"
	"sync"
	"sync/atomic"
	"time"

	"pocket32.local/pocket32/protocol"
)

// One mailbox per authenticated WSS session. Never broadcast a user's photo
// to multiple sessions or replay it to a new device on reconnect.
type sleepHub struct {
	sync.Mutex
	peers map[*sleepPeer]struct{}
}

type sleepPeer struct {
	settings atomic.Pointer[protocol.EinkSettings]
	power    atomic.Pointer[protocol.PowerSettings]
	ready    atomic.Bool
	busy     atomic.Bool
	revoked  <-chan struct{}
	done     <-chan struct{}
	send     chan protocol.Message
	ack      chan protocol.Message
}

func (h *sleepHub) attach(revoked, done <-chan struct{}) (*sleepPeer, func()) {
	peer := &sleepPeer{revoked: revoked, done: done, send: make(chan protocol.Message), ack: make(chan protocol.Message, 1)}
	h.Lock()
	if h.peers == nil {
		h.peers = make(map[*sleepPeer]struct{})
	}
	h.peers[peer] = struct{}{}
	h.Unlock()
	return peer, func() {
		h.Lock()
		delete(h.peers, peer)
		h.Unlock()
	}
}

func (p *sleepPeer) receive(m protocol.Message) protocol.Message {
	if m.Type == "power.ready" {
		value, err := protocol.Decode[protocol.PowerSettings](m.Payload)
		if err != nil || !value.Valid() {
			return failure(m.RequestID, "invalid_payload", language.T("Неверные настройки сна"))
		}
		p.power.Store(&value)
		return protocol.NewMessage(m.Type, m.RequestID, struct{}{})
	}
	if m.Type == "eink.ready" {
		value, err := protocol.Decode[protocol.EinkSettings](m.Payload)
		if err != nil || !value.Valid() {
			return failure(m.RequestID, "invalid_payload", language.T("Неверные настройки экрана"))
		}
		p.settings.Store(&value)
		return protocol.NewMessage(m.Type, m.RequestID, struct{}{})
	}
	if m.Type == "sleep.ready" {
		if _, err := protocol.Decode[struct{}](m.Payload); err == nil {
			p.ready.Store(true)
			return protocol.NewMessage(m.Type, m.RequestID, struct{}{})
		}
	} else if _, err := protocol.Decode[protocol.SleepAck](m.Payload); err == nil && p.busy.Load() {
		select {
		case p.ack <- m:
			return protocol.NewMessage(m.Type, m.RequestID, struct{}{})
		default:
		}
	}
	return failure(m.RequestID, "invalid_payload", language.T("Некорректное подтверждение ридера"))
}

func (h *sleepHub) single() *sleepPeer {
	h.Lock()
	defer h.Unlock()
	if len(h.peers) == 1 {
		for p := range h.peers {
			return p
		}
	}
	return nil
}

func (h *sleepHub) set(client credential, m protocol.Message) protocol.Message {
	id := m.RequestID
	if client.role != "studio" {
		return failure(id, "forbidden", language.T("Выбор заставки доступен только в Studio"))
	}
	body, err := protocol.Decode[protocol.SleepSet](m.Payload)
	image, invalid := body.Image()
	if err != nil || invalid != nil {
		return failure(id, "invalid_payload", language.T("Нужна монохромная заставка 480 × 800"))
	}
	peer := h.single()
	if peer == nil {
		return failure(id, "sleep_offline", language.T("Подключите один ридер к Bridge"))
	}
	if !peer.ready.Load() {
		return failure(id, "sleep_unsupported", language.T("Проверьте microSD и поддержку заставок в прошивке ридера"))
	}
	return peer.transfer(client, id, "sleep", "sleep.image", image, protocol.SleepSaved{Custom: image.Bits != ""})
}

func (h *sleepHub) eink(client credential, m protocol.Message) protocol.Message {
	id := m.RequestID
	if client.role != "studio" {
		return failure(id, "forbidden", language.T("Управление экраном доступно только в Studio"))
	}
	var body any = struct{}{}
	if m.Type == "eink.set" {
		value, err := protocol.Decode[protocol.EinkSettings](m.Payload)
		if err != nil || !value.Valid() {
			return failure(id, "invalid_payload", language.T("Проверьте режим и интервал экрана"))
		}
		body = value
	} else if _, err := protocol.Decode[struct{}](m.Payload); err != nil {
		return failure(id, "invalid_payload", language.T("Ожидался пустой запрос"))
	}
	peer := h.single()
	if peer == nil {
		return failure(id, "eink_offline", language.T("Подключите один ридер к Bridge"))
	}
	settings := peer.settings.Load()
	if settings == nil {
		return failure(id, "eink_unsupported", language.T("Ридер пока не сообщил настройки E-Ink. Проверьте версию прошивки"))
	}
	if m.Type == "eink.get" {
		return protocol.NewMessage("eink.settings", id, settings)
	}
	return peer.transfer(client, id, "eink", m.Type, body, struct{}{})
}

func (peer *sleepPeer) transfer(client credential, id, feature, kind string, body, resultBody any) protocol.Message {
	if !peer.busy.CompareAndSwap(false, true) {
		return failure(id, feature+"_busy", language.T("Дождитесь завершения предыдущей операции"))
	}
	defer peer.busy.Store(false)
	tx, err := randomHex(12)
	if err != nil {
		return failure(id, feature+"_failed", language.T("Не удалось начать передачу"))
	}
	timer := time.NewTimer(6 * time.Second)
	defer timer.Stop()
	message := protocol.NewMessage(kind, tx, body)
	output := peer.send
	for {
		select {
		case <-client.revoked:
			return failure(id, "auth_failed", language.T("Сессия отозвана"))
		case <-peer.revoked:
			return failure(id, feature+"_offline", language.T("Доступ ридера отозван"))
		case <-peer.done:
			return failure(id, feature+"_offline", language.T("Соединение с ридером закрыто"))
		case <-timer.C:
			return failure(id, feature+"_timeout", language.T("Ридер не подтвердил операцию"))
		case output <- message:
			output = nil
		case ack := <-peer.ack:
			if output != nil || ack.RequestID != tx || ack.Type != feature+".ack" {
				continue
			}
			result, err := protocol.Decode[protocol.SleepAck](ack.Payload)
			if err != nil || !result.OK {
				return failure(id, feature+"_failed", language.T("Не удалось выполнить операцию. Проверьте microSD"))
			}
			return protocol.NewMessage(feature+".saved", id, resultBody)
		}
	}
}

func (h *sleepHub) power(client credential, m protocol.Message) protocol.Message {
	id := m.RequestID
	if client.role != "studio" {
		return failure(id, "forbidden", language.T("Настройки сна доступны только в Studio"))
	}
	var body protocol.PowerSettings
	if m.Type == "power.set" {
		value, err := protocol.Decode[protocol.PowerSettings](m.Payload)
		if err != nil || !value.Valid() {
			return failure(id, "invalid_payload", language.T("Укажите от 1 до 1440 минут или отключите таймер"))
		}
		body = value
	} else if _, err := protocol.Decode[struct{}](m.Payload); err != nil {
		return failure(id, "invalid_payload", language.T("Ожидался пустой запрос"))
	}
	peer := h.single()
	if peer == nil {
		return failure(id, "power_offline", language.T("Подключите один ридер к Bridge"))
	}
	settings := peer.power.Load()
	if settings == nil {
		return failure(id, "power_unsupported", language.T("Ридер ещё не передал настройки сна. Проверьте версию прошивки"))
	}
	if m.Type == "power.get" {
		return protocol.NewMessage("power.settings", id, settings)
	}
	return peer.transfer(client, id, "power", "power.set", body, struct{}{})
}
