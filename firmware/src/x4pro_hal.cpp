#include "x4pro_hal.hpp"

#include <XteinkDetect.h>
#include <driver/gpio.h>
#include <esp_sleep.h>
#ifdef POCKET32_SETTINGS
#include <Wire.h>
#include <pocket32/rtc.hpp>
#endif

#include <cmath>
#include <esp_heap_caps.h>
#include <string_view>

namespace pocket {
namespace {
Point panelPoint(float x, float y) {
  return {int(std::lround(std::clamp(x, 0.f, 1.f) * (panelWidth - 1))),
          int(std::lround(std::clamp(y, 0.f, 1.f) * (panelHeight - 1)))};
}

#ifdef POCKET32_SETTINGS
uint8_t rtcAddress() {
  const auto& sensors = BoardConfig::ACTIVE.sensors;
  return sensors.rtcType == BoardConfig::RtcType::Pcf8563 && sensors.i2cBus == 0 ? sensors.rtcAddr : 0;
}

std::optional<std::array<uint8_t, 9>> readRtc(uint8_t address) {
  if (!address) return std::nullopt;
  std::array<uint8_t, 9> registers{};
  Wire.beginTransmission(address);
  const bool queued = Wire.write(uint8_t(0)) == 1;
  if (Wire.endTransmission(!queued) != 0 || !queued ||
      Wire.requestFrom(address, registers.size()) != registers.size()) return std::nullopt;
  for (auto& field : registers) {
    const int byte = Wire.read();
    if (byte < 0) return std::nullopt;
    field = uint8_t(byte);
  }
  return registers;
}

bool writeRtc(uint8_t address, uint8_t reg, const uint8_t* data, size_t length) {
  Wire.beginTransmission(address);
  const bool queued = Wire.write(reg) == 1 && Wire.write(data, length) == length;
  const auto status = Wire.endTransmission();
  return queued && status == 0;
}
#endif
}  // namespace

#ifdef POCKET32_SETTINGS
void X4ProHal::beginSettingsHardware() {
  frontlight_.begin();
  frontlight_.off();
  const auto statusPin = BoardConfig::ACTIVE.batteryChargeStatus;
  if (statusPin >= 0) pinMode(statusPin, INPUT);
}

void X4ProHal::setFrontlight(uint8_t brightness, uint8_t warmth) {
  if (frontlight_.colorTemperature() != warmth) frontlight_.setColorTemperature(warmth);
  if (frontlight_.brightness() != brightness) frontlight_.setBrightness(brightness);
}

std::optional<bool> X4ProHal::charging() const {
  const auto& board = BoardConfig::ACTIVE;
  if (board.batteryChargeStatus < 0) return std::nullopt;
  return digitalRead(board.batteryChargeStatus) == (board.batteryChargeStatusActiveHigh ? HIGH : LOW);
}

BatteryReading X4ProHal::battery() const {
  const auto& board = BoardConfig::ACTIVE;
  BatteryReading reading;
  reading.charging = charging();
  const auto& gauge = board.batteryGauge;
  if (gauge.gaugeType != BoardConfig::GaugeType::Cw2017 || !gauge.gaugeAddr) return reading;
  const auto reg = [addr = gauge.gaugeAddr](uint8_t address) -> std::optional<uint8_t> {
    Wire.beginTransmission(addr);
    const bool queued = Wire.write(address) == 1;
    if (Wire.endTransmission(!queued) != 0 || !queued || Wire.requestFrom(addr, size_t(1)) != 1) return std::nullopt;
    const auto byte = Wire.read();
    return byte >= 0 ? std::optional<uint8_t>(uint8_t(byte)) : std::nullopt;
  };
  const auto mode = reg(0x08), version = reg(0x00), config = reg(0x0b), percent = reg(0x04);
  if (mode && version && config && percent) reading.percent = cw2017Percent(*mode, *version, *config, *percent);
  return reading;
}

std::optional<int64_t> X4ProHal::rtcTime() const {
  const auto registers = readRtc(rtcAddress());
  if (!registers) return std::nullopt;
  RtcRegisters calendar{};
  std::copy_n(registers->begin() + 2, calendar.size(), calendar.begin());
  return decodeBm8563((*registers)[0], calendar);
}

bool X4ProHal::setRtcUtc(int64_t epoch) const {
  const auto calendar = encodeBm8563(epoch);
  if (!calendar) return false;
  const auto address = rtcAddress();
  const auto old = readRtc(address);
  if (!old || ((*old)[0] & rtcTestModes) || !writeRtc(address, 2, calendar->data(), calendar->size())) return false;
  if ((*old)[0] & rtcStop) {
    const uint8_t control = (*old)[0] & ~rtcStop;
    if (!writeRtc(address, 0, &control, 1)) return false;
  }
  const auto verified = rtcTime();
  return verified && *verified >= epoch && *verified - epoch <= 1;
}
#endif

bool X4ProHal::begin() {
  BoardConfig::holdPowerRails();
  freeink::applyXteinkDisplayController();
  display_.begin();
  input_.begin();
  const auto& probe = freeink::getXteinkDisplayProbeDiag();
  Serial.printf("Display controller=%s probe=%u touchConfigured=%u\n",
                display_.getControllerName() ? display_.getControllerName() : "unknown",
                unsigned(probe.verdict), unsigned(input_.hasTouch()));
  return display_.getFrameBuffer() && display_.getDisplayWidth() == panelWidth &&
         display_.getDisplayHeight() == panelHeight && display_.getBufferSize() == MonoFrame::size;
}

bool X4ProHal::recoveryKeyHeld() const {
  // Use the physical Down switch. Touch aliases Down, and Left is a boot strap on the X4 Pro.
  const auto pin = BoardConfig::ACTIVE.input.down;
  return pin >= 0 && digitalRead(pin) == LOW;
}

InputSnapshot X4ProHal::pollInput() {
  input_.update();
  // The SDK maps the board's physical left/right switches to Up/Down.
  InputSnapshot sample{{
      input_.isPressed(InputManager::BTN_UP),
      input_.isPressed(InputManager::BTN_DOWN),
      input_.isHomeKeyDown(),
      input_.isPressed(InputManager::BTN_POWER),
  }, std::nullopt, input_.isTouchPressed()};
  float x0, y0, x1, y1;
  if (input_.wasSwipe(x0, y0, x1, y1)) {
    sample.panel = PanelGesture{panelPoint(x0, y0), panelPoint(x1, y1), true};
  } else if (input_.wasTouchTap(x0, y0)) {
    const auto point = panelPoint(x0, y0);
    sample.panel = PanelGesture{point, point, false};
  }
  return sample;
}

bool X4ProHal::ready() {
  if (display_.refreshBusy()) return false;
  if (display_.isRefreshPending()) display_.waitRefreshComplete();
  return true;
}

SleepWake X4ProHal::lightSleep() const {
  const auto& input = BoardConfig::ACTIVE.input;
  if (!GPIO_IS_VALID_GPIO(input.power)) return SleepWake::unavailable;
  const auto pin = static_cast<gpio_num_t>(input.power);
  const auto level = input.powerActiveHigh ? 1 : 0;
  if (gpio_get_level(pin) == level) return SleepWake::power;
  if (gpio_wakeup_enable(pin, level ? GPIO_INTR_HIGH_LEVEL : GPIO_INTR_LOW_LEVEL) != ESP_OK) {
    return SleepWake::unavailable;
  }

  const bool gpioEnabled = esp_sleep_enable_gpio_wakeup() == ESP_OK;
  // The periodic wake also keeps the console reachable if USB is plugged in while asleep.
  const bool timerEnabled = gpioEnabled && esp_sleep_enable_timer_wakeup(1000000) == ESP_OK;
  const auto result = timerEnabled ? esp_light_sleep_start() : ESP_ERR_INVALID_STATE;
  const auto wake = esp_sleep_get_wakeup_cause();
  if (timerEnabled) esp_sleep_disable_wakeup_source(ESP_SLEEP_WAKEUP_TIMER);
  if (gpioEnabled) esp_sleep_disable_wakeup_source(ESP_SLEEP_WAKEUP_GPIO);
  gpio_wakeup_disable(pin);
  if (gpio_get_level(pin) == level || (result == ESP_OK && wake == ESP_SLEEP_WAKEUP_GPIO)) {
    return SleepWake::power;
  }
  return result == ESP_OK && wake == ESP_SLEEP_WAKEUP_TIMER ? SleepWake::timer : SleepWake::unavailable;
}

bool X4ProHal::acceptsWindows() const {
#if defined(POCKET32_WIFI_TRIAL) || (defined(POCKET32_DIAGNOSTIC_WINDOWED) && POCKET32_DIAGNOSTIC_WINDOWED)
  const auto controller = BoardConfig::ACTIVE.displayController;
  const auto& probe = freeink::getXteinkDisplayProbeDiag();
  if (!probe.valid || probe.busyTimedOut ||
      probe.verdict == unsigned(freeink::DisplayControllerVerdict::Inconclusive)) return false;
  const auto name = display_.getControllerName();
  if (!name) return false;
  if (controller == BoardConfig::DisplayController::UC8279) return std::string_view(name) == "UC8279";
  // Single-buffer SSD1677 allocates a temporary byte per eight window pixels.
  return controller == BoardConfig::DisplayController::SSD1677 && std::string_view(name) == "SSD1677" &&
         heap_caps_get_largest_free_block(MALLOC_CAP_INTERNAL | MALLOC_CAP_8BIT) >= MonoFrame::size / 8 + 4096;
#else
  return false;
#endif
}

void X4ProHal::present(const MonoFrame& pixels, RefreshKind mode, Rect dirty) {
  // Pocket Protocol stores one for black. The SDK frame stores one for white.
  std::transform(pixels.bytes().begin(), pixels.bytes().end(), display_.getFrameBuffer(),
                 [](uint8_t byte) { return uint8_t(~byte); });
  if (mode == RefreshKind::window) {
    display_.displayWindow(dirty.x, dirty.y, dirty.width, dirty.height);
  } else {
    const auto waveform = mode == RefreshKind::full ? EInkDisplay::FULL_REFRESH : EInkDisplay::FAST_REFRESH;
#if defined(POCKET32_WIFI_TRIAL) || (defined(POCKET32_DIAGNOSTIC_WINDOWED) && POCKET32_DIAGNOSTIC_WINDOWED)
    // The single-buffer SSD1677 window reads the prior frame from RED. Async
    // displayStart uses a host shadow and may leave RED one frame behind.
    if (BoardConfig::ACTIVE.displayController == BoardConfig::DisplayController::SSD1677) {
      display_.displayBuffer(waveform, false);
      return;
    }
#endif
    display_.displayBufferAsync(waveform);
  }
}

}  // namespace pocket
