#pragma once

#include <cstdint>
#include <string_view>

namespace pocket::trial {
constexpr uint32_t slotSize = 0x7e0000;

constexpr bool layout(uint32_t a, uint32_t aSize, uint32_t b, uint32_t bSize,
                      uint32_t data, uint32_t dataSize) {
  return a == 0x10000 && b == 0x7f0000 && aSize == slotSize && bSize == slotSize &&
         data == 0xe000 && dataSize == 8192;
}

// ESP-IDF OTA sequence is one based. Only accept the immediately preceding,
// previously bootable slot, never a pending, aborted or invalid image.
constexpr bool previous(unsigned running, uint32_t seq, uint32_t state,
                        uint32_t oldSeq, uint32_t oldState) {
  return oldSeq > 0 && seq < UINT32_MAX - 1 && seq == oldSeq + 1 &&
         running == (seq - 1) % 2 && (state <= 2 || state == UINT32_MAX) &&
         (oldState == 2 || oldState == UINT32_MAX);
}

constexpr bool restartAllowed(bool armed, bool left, bool right) {
  return armed && !left && !right;
}

constexpr bool stockProject(std::string_view name) {
  return name == "XTEink X4 Pro" || name == "Xteink X4 Pro" || name == "XTEINK X4 Pro" ||
         name == "ESP32S3_X4_TL_SSD1677";
}
}  // namespace pocket::trial
