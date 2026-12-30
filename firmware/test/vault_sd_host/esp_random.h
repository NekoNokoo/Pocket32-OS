#pragma once

#include <cstddef>
#include <cstdint>
#include <random>

inline void esp_fill_random(void* out, size_t size) {
  static std::mt19937 generator(32);
  auto* bytes = static_cast<uint8_t*>(out);
  for (size_t i = 0; i < size; ++i) bytes[i] = uint8_t(generator());
}
