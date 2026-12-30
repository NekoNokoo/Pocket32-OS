#pragma once
#include <cstring>
#include <cstdint>
#include <algorithm>
#include <string_view>

namespace pocket {
// Strings point into a writable, boot-lifetime SD buffer. Never use translated
// printf formats unless every conversion matches the source exactly.
class Language {
  // Offsets keep the index at two bytes per phrase on ESP32.
  static constexpr size_t entries = 252;
  uint16_t keys[entries]{};
  const char* buffer = nullptr;
  static bool formats(const char* a, const char* b) {
    for (;;) {
      a = std::strchr(a, '%');
      b = std::strchr(b, '%');
      if (!a || !b) return a == b;
      ++a;
      ++b;
      if (!*a) return !*b;
      while (*a && std::strchr("0123456789l", *a)) if (*a++ != *b++) return false;
      if (*a != *b || !*a || !std::strchr("%us", *a)) return false;
      ++a;
      ++b;
      if (!*a) return !*b;
    }
  }
 public:
  static constexpr size_t limit = 32768;
  bool load(char* data, size_t size) {
    buffer = nullptr;
    constexpr std::string_view header = "Pocket32/en/1\n";
    if (!data || size > limit || size <= header.size() ||
        std::memcmp(data, header.data(), header.size()) || std::memchr(data, 0, size)) return false;
    auto end = data + size;
    auto start = data + header.size();
    size_t count = 0;
    for (auto line = start; line < end;) {
      auto next = static_cast<char*>(std::memchr(line, '\n', end-line));
      if (!next || next-line > 512) return false;
      *next = 0;
      auto value = std::strchr(line, '\t');
      if (!value || value == line) return false;
      *value++ = 0;
      if (!*value || std::strpbrk(value, "\t\r") || !formats(line, value)) return false;
      if (count == entries) return false;
      keys[count++] = uint16_t(line - data);
      line = next+1;
    }
    if (count != entries) return false;
    std::sort(keys, keys + entries, [data](auto a, auto b) {
      return std::strcmp(data + a, data + b) < 0;
    });
    for (size_t i = 1; i < entries; ++i)
      if (!std::strcmp(data + keys[i-1], data + keys[i])) return false;
    buffer = data;
    return true;
  }
  const char* lookup(const char* key) const {
    if (!buffer) return key;
    auto match = std::lower_bound(keys, keys + entries, key, [this](auto offset, auto value) {
      return std::strcmp(buffer + offset, value) < 0;
    });
    if (match == keys + entries || std::strcmp(buffer + *match, key)) return key;
    return buffer + *match + std::strlen(key) + 1;
  }
};
inline Language language;
inline const char* tr(const char* key) { return language.lookup(key); }
}
