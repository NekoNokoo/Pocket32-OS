#pragma once

#include <array>
#include <cstdint>
#include <optional>

namespace pocket {

struct EinkSettings {
  unsigned mode = 0;
  unsigned fullAfter = 12;
  unsigned intervalMs = 0;

  bool valid() const {
    if (intervalMs && (intervalMs < 1000 || intervalMs > 60000)) return false;
    return (mode == 0 && fullAfter == 12) || (mode == 1 && fullAfter == 60) ||
           (mode == 2 && fullAfter == 300) || (mode == 3 && fullAfter >= 12 && fullAfter <= 300);
  }
};

struct EinkRecord {
  EinkSettings settings;
  uint32_t generation;
};

using EinkBytes = std::array<uint8_t, 16>;

inline EinkBytes encodeEink(EinkSettings settings, uint32_t generation) {
  EinkBytes bytes{'E', 'I', 1, uint8_t(settings.mode), uint8_t(settings.fullAfter), uint8_t(settings.fullAfter >> 8),
                  uint8_t(settings.intervalMs), uint8_t(settings.intervalMs >> 8)};
  for (int i = 0; i < 4; ++i) bytes[8 + i] = uint8_t(generation >> (8 * i));
  uint32_t checksum = 2166136261u;
  for (int i = 0; i < 12; ++i) checksum = (checksum ^ bytes[i]) * 16777619u;
  for (int i = 0; i < 4; ++i) bytes[12 + i] = uint8_t(checksum >> (8 * i));
  return bytes;
}

inline std::optional<EinkRecord> decodeEink(const EinkBytes& bytes) {
  EinkSettings settings{bytes[3], bytes[4] + 256u * bytes[5], bytes[6] + 256u * bytes[7]};
  uint32_t generation = 0;
  for (int i = 0; i < 4; ++i) generation |= uint32_t(bytes[8 + i]) << (8 * i);
  if (!settings.valid() || encodeEink(settings, generation) != bytes) return std::nullopt;
  return EinkRecord{settings, generation};
}

}  // namespace pocket
