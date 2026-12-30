#pragma once

#include <cstdint>

namespace pocket {

inline constexpr uint32_t safeBootHoldMs = 600;

template <typename Clock, typename Held, typename Wait>
bool safeBootRequested(Clock now, Held held, Wait wait) {
  const uint32_t start = now();
  while (held()) {
    if (uint32_t(now() - start) >= safeBootHoldMs) return true;
    wait(10);
  }
  return false;
}

}  // namespace pocket
