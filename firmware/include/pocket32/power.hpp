#pragma once

#include <pocket32/power_settings.hpp>

namespace pocket {

enum class PowerTransition { none, sleep, wake, settings };

class PowerManager {
 public:
  explicit PowerManager(uint32_t now, uint32_t idleMs = 300000) : idleMs_(idleMs), lastActivity_(now) {}

  void configure(PowerSettings settings, uint32_t now) {
    if (!settings.valid()) return;
    settings_ = settings;
    idleMs_ = settings.minutes * 60000u;
    lastActivity_ = now;
    connectedOnce_ = online_ = charging_ = false;
  }

  bool sleeping() const { return sleeping_; }

  void wake(uint32_t now) {
    sleeping_ = false;
    connectedOnce_ = online_ = charging_ = false;
    waitingForRelease_ = true;
    down_ = false;
    lastActivity_ = now;
  }

  PowerTransition update(uint32_t now, bool powerPressed, bool activity,
                         bool online = false, bool charging = false) {
    if (sleeping_) {
      if (!powerPressed) return PowerTransition::none;
      wake(now);
      return PowerTransition::wake;
    }
    if (waitingForRelease_) {
      // The GPIO can wake the CPU before the debounced press is visible.
      if (!powerPressed && now - lastActivity_ >= 50) {
        waitingForRelease_ = false;
        lastActivity_ = now;
      }
      return PowerTransition::none;
    }
    // A reconnect cancels the previous countdown. Give a full interval after either hold ends.
    if ((online_ && !online && settings_.keepOnline) ||
        (charging_ && !charging && settings_.keepCharging)) lastActivity_ = now;
    online_ = online;
    charging_ = charging;
    connectedOnce_ = connectedOnce_ || online;
    const bool hold = (settings_.keepOnline && (online || (connectedOnce_ && !settings_.afterDisconnect))) ||
                      (settings_.keepCharging && charging);
    if (hold || activity || powerPressed || down_) lastActivity_ = now;
    if (powerPressed != down_) {
      down_ = powerPressed;
      if (down_) pressedAt_ = now;
      else if (now - pressedAt_ < 500) return sleep();
      else return PowerTransition::settings;
    }
    return idleMs_ && now - lastActivity_ >= idleMs_ ? sleep() : PowerTransition::none;
  }

 private:
  PowerTransition sleep() {
    sleeping_ = true;
    return PowerTransition::sleep;
  }

  PowerSettings settings_{};
  bool connectedOnce_ = false, online_ = false, charging_ = false;
  uint32_t idleMs_;
  uint32_t lastActivity_;
  uint32_t pressedAt_ = 0;
  bool down_ = false;
  bool sleeping_ = false;
  bool waitingForRelease_ = false;
};

}  // namespace pocket
