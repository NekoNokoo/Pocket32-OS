#pragma once

#include <array>
#include <optional>

#include <BoardConfig.h>
#include <EInkDisplay.h>
#include <InputManager.h>

#include <pocket32/graphics.hpp>
#include <pocket32/input.hpp>

#ifdef POCKET32_SETTINGS
#include <FrontlightManager.h>
#include <pocket32/quick_settings.hpp>
#endif

namespace pocket {

struct PanelGesture {
  Point first;
  Point last;
  bool swipe;
};

struct InputSnapshot {
  std::array<bool, buttonCount> down;
  std::optional<PanelGesture> panel;
  bool touchDown;
};

enum class SleepWake { timer, power, unavailable };

class X4ProHal {
 public:
  bool begin();
  InputSnapshot pollInput();
  bool recoveryKeyHeld() const;
  bool ready();
  bool acceptsWindows() const;
  void present(const MonoFrame& pixels, RefreshKind mode, Rect dirty);
  SleepWake lightSleep() const;
#ifdef POCKET32_SETTINGS
  void beginSettingsHardware();
  void setFrontlight(uint8_t brightness, uint8_t warmth);
  std::optional<bool> charging() const;
  BatteryReading battery() const;
  std::optional<int64_t> rtcTime() const;
  bool setRtcUtc(int64_t epoch) const;
#endif

 private:
  static constexpr auto pins_ = BoardConfig::DEFAULT_DEVICE.display;
  EInkDisplay display_{pins_.sclk, pins_.mosi, pins_.cs, pins_.dc, pins_.rst, pins_.busy};
  InputManager input_;
#ifdef POCKET32_SETTINGS
  FrontlightManager frontlight_;
#endif
};

}  // namespace pocket
