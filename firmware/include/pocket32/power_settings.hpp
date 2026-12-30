#pragma once

#include <array>
#include <cstdint>
#include <optional>

namespace pocket {

struct PowerSettings {
  unsigned minutes = 5;  // 0 disables automatic sleep only.
  bool keepOnline = true;
  bool keepCharging = true;
  bool afterDisconnect = true;
  bool valid() const { return minutes <= 1440; }
};

struct PowerRecord {
  PowerSettings settings;
  uint32_t generation;
};

using PowerBytes = std::array<uint8_t, 16>;

inline PowerBytes encodePower(PowerSettings settings, uint32_t generation) {
  PowerBytes bytes{'P', 'W', 1, uint8_t(settings.keepOnline), uint8_t(settings.keepCharging),
                   uint8_t(settings.afterDisconnect), uint8_t(settings.minutes), uint8_t(settings.minutes >> 8)};
  for (int i = 0; i < 4; ++i) bytes[8 + i] = uint8_t(generation >> (8 * i));
  uint32_t checksum = 2166136261u;
  for (int i = 0; i < 12; ++i) checksum = (checksum ^ bytes[i]) * 16777619u;
  for (int i = 0; i < 4; ++i) bytes[12 + i] = uint8_t(checksum >> (8 * i));
  return bytes;
}

inline std::optional<PowerRecord> decodePower(const PowerBytes& bytes) {
  PowerSettings settings{bytes[6] + 256u * bytes[7], bool(bytes[3]), bool(bytes[4]), bool(bytes[5])};
  uint32_t generation = 0;
  for (int i = 0; i < 4; ++i) generation |= uint32_t(bytes[8 + i]) << (8 * i);
  if (!settings.valid() || encodePower(settings, generation) != bytes) return std::nullopt;
  return PowerRecord{settings, generation};
}

}  // namespace pocket
