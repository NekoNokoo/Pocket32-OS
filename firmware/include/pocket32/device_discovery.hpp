#pragma once

#include <array>
#include <cstdio>
#include <cstdint>
#include <string_view>

namespace pocket {

struct BridgeCandidate {
  std::array<uint8_t, 4> ip{};
  uint16_t port = 0;

  bool operator==(const BridgeCandidate& other) const { return ip == other.ip && port == other.port; }
};

inline bool matchesBridgeInstance(std::string_view instance, const std::array<uint8_t, 32>& pin, uint16_t port) {
  if (!port) return false;
  constexpr std::string_view prefix = "pocket32-";
  constexpr char hex[] = "0123456789abcdef";
  char expected[32]{};
  prefix.copy(expected, prefix.size());
  for (size_t i = 0; i < 8; ++i) {
    expected[prefix.size() + 2 * i] = hex[pin[i] >> 4];
    expected[prefix.size() + 2 * i + 1] = hex[pin[i] & 15];
  }
  constexpr auto suffix = prefix.size() + 16;
  std::snprintf(expected + suffix, sizeof(expected) - suffix, "-%u", unsigned(port));
  const std::string_view name(expected);
  if (instance.size() != name.size()) return false;
  for (size_t i = 0; i < name.size(); ++i) {
    const char ch = instance[i];
    if ((ch >= 'A' && ch <= 'Z' ? ch + 32 : ch) != name[i]) return false;
  }
  return true;
}

inline bool localBridgeCandidate(const BridgeCandidate& candidate, const std::array<uint8_t, 4>& local,
                                 const std::array<uint8_t, 4>& mask) {
  if (!candidate.port || candidate.ip == local || candidate.ip[0] == 0 ||
      candidate.ip[0] == 127 || candidate.ip[0] >= 224) return false;
  bool masked = false;
  bool hostBitSet = false;
  bool hostBitClear = false;
  for (size_t i = 0; i < mask.size(); ++i) {
    if ((candidate.ip[i] & mask[i]) != (local[i] & mask[i])) return false;
    const auto hostMask = uint8_t(~mask[i]);
    masked |= mask[i] != 0;
    hostBitSet |= (candidate.ip[i] & hostMask) != 0;
    hostBitClear |= (candidate.ip[i] & hostMask) != hostMask;
  }
  return masked && hostBitSet && hostBitClear;
}

}  // namespace pocket
