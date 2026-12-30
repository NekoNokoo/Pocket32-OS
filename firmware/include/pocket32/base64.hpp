#pragma once

#include <cstdint>
#include <string_view>

namespace pocket {

inline int base64Digit(char ch) {
  if (ch >= 'A' && ch <= 'Z') return ch - 'A';
  if (ch >= 'a' && ch <= 'z') return ch - 'a' + 26;
  if (ch >= '0' && ch <= '9') return ch - '0' + 52;
  if (ch == '+') return 62;
  if (ch == '/') return 63;
  return -1;
}

template <typename Sink>
bool readBase64(std::string_view encoded, size_t total, Sink write) {
  if (encoded.size() != (total + 2) / 3 * 4) return false;
  size_t offset = 0;
  for (size_t i = 0; i < encoded.size(); i += 4) {
    const int a = base64Digit(encoded[i]);
    const int b = base64Digit(encoded[i + 1]);
    if (a < 0 || b < 0) return false;
    const size_t remaining = total - offset;
    if (!write(offset++, uint8_t((a << 2) | (b >> 4)))) return false;
    if (remaining == 1) return (b & 15) == 0 && encoded[i + 2] == '=' && encoded[i + 3] == '=';
    const int c = base64Digit(encoded[i + 2]);
    if (c < 0 || !write(offset++, uint8_t((b << 4) | (c >> 2)))) return false;
    if (remaining == 2) return (c & 3) == 0 && encoded[i + 3] == '=';
    const int d = base64Digit(encoded[i + 3]);
    if (d < 0 || !write(offset++, uint8_t((c << 6) | d))) return false;
  }
  return offset == total;
}

}  // namespace pocket
