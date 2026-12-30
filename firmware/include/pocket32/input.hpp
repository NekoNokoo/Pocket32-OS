#pragma once

#include <cstddef>
#include <cstdint>

namespace pocket {

enum class Button : uint8_t { left, right, home, power };
inline constexpr size_t buttonCount = 4;

enum class Gesture { none, shortPress, longPress, doublePress };

struct ButtonEvents {
  Gesture first = Gesture::none;
  Gesture second = Gesture::none;
};

class ButtonGestures {
 public:
  void discard(bool pressed) {
    down_ = false;
    shortPending_ = false;
    waitingForRelease_ = pressed;
  }

  // The HAL supplies debounced levels. Durations mirror Simulator's physical keys.
  ButtonEvents update(bool pressed, uint32_t now) {
    ButtonEvents events;
    if (waitingForRelease_) {
      waitingForRelease_ = pressed;
      return events;
    }
    if (shortPending_ && now - releasedAt_ >= doubleMs) {
      shortPending_ = false;
      events.first = Gesture::shortPress;
    }
    if (pressed == down_) return events;
    down_ = pressed;
    if (pressed) {
      downAt_ = now;
      return events;
    }

    Gesture release = Gesture::none;
    if (now - downAt_ >= longMs) {
      shortPending_ = false;
      release = Gesture::longPress;
    } else if (shortPending_) {
      shortPending_ = false;
      release = Gesture::doublePress;
    } else {
      shortPending_ = true;
      releasedAt_ = now;
    }
    if (events.first == Gesture::none) events.first = release;
    else events.second = release;
    return events;
  }

 private:
  static constexpr uint32_t longMs = 500;
  static constexpr uint32_t doubleMs = 260;
  bool down_ = false;
  bool shortPending_ = false;
  uint32_t downAt_ = 0;
  uint32_t releasedAt_ = 0;
  bool waitingForRelease_ = false;
};

}  // namespace pocket
