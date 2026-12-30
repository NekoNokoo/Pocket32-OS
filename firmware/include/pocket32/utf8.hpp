#pragma once

#include <cstdint>
#include <string_view>

namespace pocket {

inline uint32_t nextRune(std::string_view& text) {
  if (text.empty()) return 0;
  const auto lead = uint8_t(text.front());
  text.remove_prefix(1);
  if (lead < 0x80) return lead;
  if (lead < 0xc2 || lead > 0xf4) return 0xfffd;
  const unsigned followers = lead < 0xe0 ? 1 : lead < 0xf0 ? 2 : 3;
  if (text.size() < followers) return 0xfffd;
  uint32_t rune = lead & (0x7fu >> (followers + 1));
  for (unsigned i = 0; i < followers; ++i) {
    const auto next = uint8_t(text[i]);
    if ((next & 0xc0u) != 0x80u) return 0xfffd;
    rune = (rune << 6) | (next & 0x3fu);
  }
  text.remove_prefix(followers);
  return rune;
}

}  // namespace pocket
