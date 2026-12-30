#pragma once

#include <algorithm>
#include <array>
#include <cstddef>
#include <cstdint>

namespace pocket {

inline constexpr int panelWidth = 800;
inline constexpr int panelHeight = 480;

enum class Orientation { landscape, portrait };

struct Point {
  int x;
  int y;
  constexpr bool operator==(Point other) const { return x == other.x && y == other.y; }
};

struct Rect {
  int x = 0;
  int y = 0;
  int width = 0;
  int height = 0;
  constexpr bool empty() const { return width <= 0 || height <= 0; }
  constexpr bool operator==(Rect other) const {
    return x == other.x && y == other.y && width == other.width && height == other.height;
  }
};

constexpr int logicalWidth(Orientation orientation) {
  return orientation == Orientation::landscape ? panelWidth : panelHeight;
}

constexpr int logicalHeight(Orientation orientation) {
  return orientation == Orientation::landscape ? panelHeight : panelWidth;
}

// Transforms expect a point already bounded to the source extent.
constexpr Point toNative(Point logical, Orientation orientation) {
  if (orientation == Orientation::portrait) return {logical.y, panelHeight - 1 - logical.x};
  return logical;
}

constexpr Point fromNative(Point native, Orientation orientation) {
  if (orientation == Orientation::portrait) return {panelHeight - 1 - native.y, native.x};
  return native;
}

// Native-panel scan order. Rows are MSB first, with one meaning black as in Pocket Protocol.
class MonoFrame {
 public:
  static constexpr int stride = panelWidth / 8;
  static constexpr size_t size = stride * panelHeight;
  using Bytes = std::array<uint8_t, size>;

  const Bytes& bytes() const { return pixels_; }
  void clear() { pixels_.fill(0); }

  void fill(Rect logical, Orientation orientation, bool black = true) {
    if (logical.empty()) return;
    const auto firstX = std::max(0, logical.x);
    const auto firstY = std::max(0, logical.y);
    const auto pastX = std::min<int64_t>(logicalWidth(orientation), int64_t(logical.x) + logical.width);
    const auto pastY = std::min<int64_t>(logicalHeight(orientation), int64_t(logical.y) + logical.height);
    if (firstX >= pastX || firstY >= pastY) return;
    const Point first = toNative({firstX, firstY}, orientation);
    const Point last = toNative({int(pastX - 1), int(pastY - 1)}, orientation);
    const int left = std::min(first.x, last.x);
    const int right = std::max(first.x, last.x);
    const int top = std::min(first.y, last.y);
    const int bottom = std::max(first.y, last.y);

    for (int y = top; y <= bottom; ++y) {
      for (int column = left / 8; column <= right / 8; ++column) {
        const int firstBit = std::max(0, left - column * 8);
        const int lastBit = std::min(7, right - column * 8);
        const auto mask = uint8_t((0xffu >> firstBit) & (0xffu << (7 - lastBit)));
        auto& value = pixels_[size_t(y) * stride + column];
        value = black ? uint8_t(value | mask) : uint8_t(value & ~mask);
      }
    }
  }

  bool blit(Point origin, int width, int height, const uint8_t* bits, size_t length, Orientation orientation) {
    if (width <= 0 || width > panelWidth || height <= 0 || height > panelWidth || !bits) return false;
    const int sourceStride = (width + 7) / 8;
    if (length != size_t(sourceStride) * height) return false;
    const auto left = std::max<int64_t>(0, -int64_t(origin.x));
    const auto top = std::max<int64_t>(0, -int64_t(origin.y));
    const auto right = std::min<int64_t>(width, int64_t(logicalWidth(orientation)) - origin.x);
    const auto bottom = std::min<int64_t>(height, int64_t(logicalHeight(orientation)) - origin.y);
    for (int64_t y = top; y < bottom; ++y) {
      for (int64_t x = left; x < right; ++x) {
        const int sourceBit = 0x80 >> (x % 8);
        if (!(bits[y * sourceStride + x / 8] & sourceBit)) continue;
        const auto native = toNative({origin.x + int(x), origin.y + int(y)}, orientation);
        pixels_[size_t(native.y) * stride + native.x / 8] |= uint8_t(0x80 >> (native.x % 8));
      }
    }
    return true;
  }

  Rect changedRegion(const MonoFrame& previous, unsigned* changedPixels = nullptr) const {
    if (changedPixels) *changedPixels = 0;
    int firstColumn = stride;
    int firstRow = panelHeight;
    int lastColumn = -1;
    int lastRow = -1;
    for (int y = 0; y < panelHeight; ++y) {
      for (int column = 0; column < stride; ++column) {
        const auto index = size_t(y) * stride + column;
        if (pixels_[index] == previous.pixels_[index]) continue;
        if (changedPixels) *changedPixels += __builtin_popcount(pixels_[index] ^ previous.pixels_[index]);
        firstColumn = std::min(firstColumn, column);
        firstRow = std::min(firstRow, y);
        lastColumn = std::max(lastColumn, column);
        lastRow = y;
      }
    }
    if (lastRow == -1) return {};
    return {firstColumn * 8, firstRow, (lastColumn - firstColumn + 1) * 8, lastRow - firstRow + 1};
  }

 private:
  Bytes pixels_{};
};

enum class RefreshKind { none, full, fast, window };

class RefreshPlanner {
 public:
  RefreshPlanner(uint32_t intervalMs, unsigned fullAfter) : intervalMs_(intervalMs), fullAfter_(fullAfter) {}

  void configure(uint32_t intervalMs, unsigned fullAfter) {
    intervalMs_ = intervalMs;
    fullAfter_ = fullAfter;
  }

  bool ready(uint32_t now) const { return !started_ || now - last_ >= intervalMs_; }

  RefreshKind next(Rect dirty, uint32_t now, bool forceFull, bool windowSupported) const {
    if (!started_) return RefreshKind::full;
    if ((!forceFull && dirty.empty()) || !ready(now)) return RefreshKind::none;
    if (forceFull || partials_ >= fullAfter_ || changedPixels_ >= 12u * panelWidth * panelHeight) return RefreshKind::full;
    // SDK window calls block and SSD1677 allocates a contiguous temporary buffer.
    if (windowSupported && dirty.x >= 0 && dirty.y >= 0 && dirty.x % 8 == 0 && dirty.width % 8 == 0 &&
        int64_t(dirty.x) + dirty.width <= panelWidth && int64_t(dirty.y) + dirty.height <= panelHeight &&
        int64_t(dirty.width) * dirty.height <= panelWidth * panelHeight / 8) return RefreshKind::window;
    return RefreshKind::fast;
  }

  void presented(RefreshKind kind, uint32_t now, unsigned changedPixels = 0) {
    if (kind == RefreshKind::none) return;
    started_ = true;
    last_ = now;
    if (kind == RefreshKind::full) partials_ = changedPixels_ = 0;
    else {
      ++partials_;
      changedPixels_ += changedPixels;
    }
  }

 private:
  uint32_t intervalMs_;
  unsigned fullAfter_;
  bool started_ = false;
  uint32_t last_ = 0;
  unsigned partials_ = 0;
  unsigned changedPixels_ = 0;
};

}  // namespace pocket
