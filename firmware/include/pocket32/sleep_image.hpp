#pragma once

#include <cstring>
#include <pocket32/base64.hpp>
#include <pocket32/graphics.hpp>
#include <pocket32/offline_profiles.hpp>

namespace pocket {

inline constexpr size_t sleepSlot = profileStorageSlots;

// Device-wide A/B records share the profile cache scratch space under profileMutex.
// A zero-length payload is a durable reset, not a missing record.
class SleepImage {
 public:
  SleepImage(ProfileCacheStorage& storage, char* scratch) : storage_(storage), scratch_(scratch) {}

  bool render(MonoFrame& frame) {
    const auto current = latest();
    if (!current.generation || !current.custom) return false;
    frame.clear();
    return frame.blit({0, 0}, panelHeight, panelWidth, reinterpret_cast<uint8_t*>(scratch_ + headerSize),
                      MonoFrame::size, Orientation::portrait);
  }

  bool save(std::string_view bits, uint32_t expected) {
    const auto current = latest();
    if (current.generation == UINT32_MAX) return false;
    const auto next = current.generation + 1;
    const auto slot = 1 - current.slot;
    auto* body = scratch_ + headerSize;
    if (!bits.empty() && !readBase64(bits, MonoFrame::size, [body](size_t i, uint8_t value) {
          body[i] = char(value);
          return true;
        })) return false;
    const std::string_view pixels(body, bits.empty() ? 0 : MonoFrame::size);
    if (crc(pixels) != expected) return false;
    char header[headerSize] = {'P', '3', '2', bits.empty() ? 'R' : 'S'};
    put(header + 4, next);
    put(header + 8, expected);
    put(header + 12, crc({header, 12}));
    const auto mode = inspected_[slot] ? ProfileSlotWrite::replace : ProfileSlotWrite::create;
    if (!storage_.write(sleepSlot + slot, {header, headerSize}, pixels, mode)) return false;
    const auto saved = read(slot);
    return saved.generation == next && saved.custom == !bits.empty() && get(scratch_ + 8) == expected;
  }

 private:
  static constexpr size_t headerSize = 16;
  static_assert(MonoFrame::size + headerSize <= ProfileCache::bufferSize);
  struct Record {
    uint32_t generation = 0;
    size_t slot = 1;
    bool custom = false;
  };
  static uint32_t crc(std::string_view data) {
    uint32_t n = 0xffffffffu;
    for (unsigned char byte : data) {
      n ^= byte;
      for (int i = 0; i < 8; ++i) n = (n >> 1) ^ (0xedb88320u & (0u - (n & 1u)));
    }
    return ~n;
  }
  static void put(char* p, uint32_t n) {
    for (int i = 0; i < 4; ++i) p[i] = char(n >> (8 * i));
  }
  static uint32_t get(const char* p) {
    uint32_t n = 0;
    for (int i = 0; i < 4; ++i) n |= uint32_t(uint8_t(p[i])) << (8 * i);
    return n;
  }
  Record read(size_t slot) {
    const auto size = storage_.read(sleepSlot + slot, scratch_, headerSize + MonoFrame::size);
    inspected_[slot] = size.has_value();
    if (!size || (*size != headerSize && *size != headerSize + MonoFrame::size) ||
        std::memcmp(scratch_, *size == headerSize ? "P32R" : "P32S", 4) || crc({scratch_, 12}) != get(scratch_ + 12) ||
        crc({scratch_ + headerSize, *size - headerSize}) != get(scratch_ + 8)) return {};
    return {get(scratch_ + 4), slot, *size != headerSize};
  }
  Record latest() {
    const auto a = read(0);
    const auto b = read(1);
    // Re-read A if necessary to leave its pixels in scratch.
    return a.generation > b.generation ? read(0) : b;
  }

  ProfileCacheStorage& storage_;
  char* scratch_;
  bool inspected_[2]{};
};
}  // namespace pocket
