#pragma once

#include <pocket32/graphics.hpp>
#include <pocket32/eink_settings.hpp>
#include <pocket32/power_settings.hpp>

#include <optional>

#include "../../../design-system/generated/eink.h"

namespace pocket {

enum class LightChannel { brightness, warmth };
enum class SettingsHit { none, close, home, brightnessDown, brightnessUp, warmthDown, warmthUp, wifi, address, pairing, eink, power };

struct BatteryReading {
  std::optional<uint8_t> percent;
  std::optional<bool> charging;
};

constexpr std::optional<uint8_t> cw2017Percent(uint8_t mode, uint8_t version, uint8_t config, uint8_t percent) {
  if (mode != 0 || (version & 0xfd) != 0x0d || (config & 0x80) == 0 || percent > 100) return std::nullopt;
  return percent;
}

class QuickSettings {
 public:
  uint8_t brightness() const { return brightness_; }
  uint8_t warmth() const { return warmth_; }

  bool adjust(LightChannel channel, int direction) {
    auto& value = channel == LightChannel::brightness ? brightness_ : warmth_;
    const auto next = uint8_t(std::clamp(int(value) + 10 * ((direction > 0) - (direction < 0)), 0, 100));
    if (next == value) return false;
    value = next;
    return true;
  }

 private:
  uint8_t brightness_ = 0;
  uint8_t warmth_ = 50;
};

struct SettingRow {
  Rect label;
  Rect less;
  Rect value;
  Rect more;
};

struct SettingsLayout {
  SettingRow brightness;
  SettingRow warmth;
  Rect wifi;
  Rect address;
  Rect pairing;
  Rect close;
  Rect home;
  Rect power;
  Rect eink;
  Rect mode;
  Rect clear;
};

constexpr SettingsLayout settingsLayout(Orientation orientation) {
  constexpr int buttonWidth = 72;
  constexpr int buttonHeight = 56;
  constexpr int gap = eink::gap;
  constexpr int margin = eink::margin;
  const int inner = logicalWidth(orientation) - margin * 2;
  const auto row = [inner](int y) {
    return SettingRow{
        {margin, y, inner, 36},
        {margin, y + 40, buttonWidth, buttonHeight},
        {margin + buttonWidth + gap, y + 40, inner - 2 * (buttonWidth + gap), buttonHeight},
        {margin + inner - buttonWidth, y + 40, buttonWidth, buttonHeight},
    };
  };
  const int networkWidth = (inner - 2 * gap) / 3;
  const auto network = [networkWidth](int column) { return Rect{margin + (networkWidth + gap) * column, 350, networkWidth, 44}; };
  const int half = (inner - gap) / 2;
  const int footer = logicalHeight(orientation) - 80;
  return {row(138), row(250), network(0), network(1), network(2),
          {margin, footer, half, buttonHeight}, {margin + half + gap, footer, half, buttonHeight},
          {margin + inner - 196, 82, 84, 48}, {margin + inner - 100, 82, 100, 48}, {margin, 78, inner, 52}, {margin, 350, inner, 44}};
}

constexpr SettingsHit settingsTap(Orientation orientation, Point point, bool pairingAvailable = false) {
  const auto layout = settingsLayout(orientation);
  const auto contains = [point](Rect box) {
    return point.x >= box.x && point.x < box.x + box.width && point.y >= box.y && point.y < box.y + box.height;
  };
  if (contains(layout.power)) return SettingsHit::power;
  if (contains(layout.eink)) return SettingsHit::eink;
  if (contains(layout.close)) return SettingsHit::close;
  if (contains(layout.home)) return SettingsHit::home;
  if (pairingAvailable) {
    if (contains(layout.wifi)) return SettingsHit::wifi;
    if (contains(layout.address)) return SettingsHit::address;
    if (contains(layout.pairing)) return SettingsHit::pairing;
  }
  if (contains(layout.brightness.less)) return SettingsHit::brightnessDown;
  if (contains(layout.brightness.more)) return SettingsHit::brightnessUp;
  if (contains(layout.warmth.less)) return SettingsHit::warmthDown;
  if (contains(layout.warmth.more)) return SettingsHit::warmthUp;
  return SettingsHit::none;
}

struct PowerLayout {
  Rect preset, less, more, online, charging, disconnect;
};

constexpr PowerLayout powerLayout(Orientation orientation) {
  constexpr int x = eink::margin;
  const int w = logicalWidth(orientation) - 2 * x;
  return {{x + 84, 82, w - 168, 54}, {x, 82, 72, 54}, {x + w - 72, 82, 72, 54},
          {x, 154, w, 52}, {x, 218, w, 52}, {x, 282, w, 52}};
}

enum class PowerHit { none, adjust, save, cancel };

inline PowerHit powerTap(PowerSettings& draft, Orientation orientation, Point point) {
  const auto settings = settingsLayout(orientation);
  const auto boxes = powerLayout(orientation);
  const auto hit = [point](Rect box) {
    return point.x >= box.x && point.x < box.x + box.width && point.y >= box.y && point.y < box.y + box.height;
  };
  if (hit(settings.close)) return PowerHit::save;
  if (hit(settings.home)) return PowerHit::cancel;
  if (hit(boxes.preset)) {
    constexpr unsigned minutes[]{1, 5, 10, 30, 60, 180};
    const auto next = std::upper_bound(std::begin(minutes), std::end(minutes), draft.minutes);
    draft.minutes = next == std::end(minutes) ? 0 : *next;
  } else if (hit(boxes.less) || hit(boxes.more)) {
    draft.minutes = std::clamp(int(draft.minutes) + (hit(boxes.less) ? -1 : 1), 0, 1440);
  } else if (hit(boxes.online)) draft.keepOnline = !draft.keepOnline;
  else if (hit(boxes.charging)) draft.keepCharging = !draft.keepCharging;
  else if (hit(boxes.disconnect) && draft.keepOnline) draft.afterDisconnect = !draft.afterDisconnect;
  else return PowerHit::none;
  return PowerHit::adjust;
}

enum class EinkHit { none, adjust, save, cancel, clear };

inline EinkHit einkTap(EinkSettings& draft, Orientation orientation, Point point) {
  const auto layout = settingsLayout(orientation);
  const auto contains = [point](Rect box) {
    return point.x >= box.x && point.x < box.x + box.width && point.y >= box.y && point.y < box.y + box.height;
  };
  if (contains(layout.close)) return EinkHit::save;
  if (contains(layout.home)) return EinkHit::cancel;
  if (contains(layout.clear)) return EinkHit::clear;
  if (contains(layout.mode)) {
    draft.mode = (draft.mode + 1) % 4;
    constexpr unsigned limits[]{12, 60, 300};
    if (draft.mode < 3) draft.fullAfter = limits[draft.mode];
    return EinkHit::adjust;
  }
  const auto delta = [&](const SettingRow& row) {
    if (contains(row.less)) return -1;
    if (contains(row.more)) return 1;
    return 0;
  };
  if (const auto step = delta(layout.brightness)) {
    draft.mode = 3;
    draft.fullAfter = std::clamp(int(draft.fullAfter) + step, 12, 300);
    return EinkHit::adjust;
  }
  if (const auto step = delta(layout.warmth)) {
    draft.intervalMs = std::clamp(int(draft.intervalMs / 1000) + step, 0, 60) * 1000;
    return EinkHit::adjust;
  }
  return EinkHit::none;
}

}  // namespace pocket
