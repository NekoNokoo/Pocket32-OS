#pragma once

#include <pocket32/graphics.hpp>

#include <cstring>
#include <string_view>

#include "../../../design-system/generated/eink.h"

namespace pocket {

enum class KeyboardMode { text, password, pairing };
enum class KeyboardPage { english, russian, digits, symbols, hex };
enum class KeyAction { none, character, language, digits, symbols, shift, left, right, erase, cancel, enter };

struct Key {
  KeyAction action = KeyAction::none;
  char32_t character = 0;
};

inline size_t encodeKeyboardRune(char32_t rune, char (&out)[4]) {
  if (rune >= 0x20 && rune <= 0x7e) {
    out[0] = char(rune);
    return 1;
  }
  if (rune < 0x400 || rune > 0x45f) return 0;
  out[0] = char(0xc0 | (rune >> 6));
  out[1] = char(0x80 | (rune & 0x3f));
  return 2;
}

class Keyboard {
 public:
  static constexpr size_t maxBytes = 128;
  struct Visible {
    std::array<char, maxBytes> bytes{};
    size_t used = 0;
    size_t cursor = 0;
    std::string_view text() const { return {bytes.data(), used}; }
  };

  explicit Keyboard(KeyboardMode mode) : mode_(mode), page_(initialPage()) {}
  ~Keyboard() { clear(); }
  Keyboard(const Keyboard&) = delete;
  Keyboard& operator=(const Keyboard&) = delete;
  KeyboardPage page() const { return page_; }
  bool shifted() const { return shift_; }
  size_t cursor() const { return cursor_; }
  std::string_view value() const { return {text_.data(), used_}; }
  bool ready() const { return mode_ == KeyboardMode::pairing ? used_ == 12 : used_ != 0; }

  void clear() {
    auto* bytes = static_cast<volatile char*>(text_.data());
    for (size_t i = 0; i < text_.size(); ++i) bytes[i] = 0;
    used_ = cursor_ = 0;
    shift_ = false;
    page_ = initialPage();
  }

  void start(KeyboardMode mode, std::string_view initial = {}, KeyboardPage page = KeyboardPage::english) {
    clear();
    mode_ = mode;
    page_ = mode == KeyboardMode::pairing ? KeyboardPage::hex : page;
    if (mode != KeyboardMode::text || initial.size() > maxBytes || initial.find('\0') != initial.npos) return;
    // Initial values are already validated UTF-8 from the local settings transport.
    std::copy(initial.begin(), initial.end(), text_.begin());
    used_ = cursor_ = initial.size();
  }

  Visible visible() const {
    Visible output;
    if (mode_ == KeyboardMode::text) {
      output.bytes = text_;
      output.used = used_;
      output.cursor = cursor_;
    } else {
      for (size_t byte = 0; byte < used_; ++byte) {
        if (continuation(text_[byte])) continue;
        output.bytes[output.used++] = '*';
        if (byte < cursor_) ++output.cursor;
      }
    }
    return output;
  }

  char32_t displayRune(char32_t rune) const {
    if (!shift_) return rune;
    if ((rune >= U'a' && rune <= U'z') || (rune >= U'а' && rune <= U'я')) return rune - 32;
    return rune == U'ё' ? U'Ё' : rune;
  }

  bool press(Key key) {
    switch (key.action) {
      case KeyAction::character: return insert(displayRune(key.character));
      case KeyAction::left: return left();
      case KeyAction::right:
        if (cursor_ == used_) return false;
        do { ++cursor_; } while (cursor_ < used_ && continuation(text_[cursor_]));
        return true;
      case KeyAction::erase: {
        const size_t end = cursor_;
        if (!left()) return false;
        std::memmove(text_.data() + cursor_, text_.data() + end, used_ - end);
        const auto size = used_ - (end - cursor_);
        std::fill(text_.begin() + size, text_.begin() + used_, '\0');
        used_ = size;
        return true;
      }
      case KeyAction::language: return select(page_ == KeyboardPage::russian ? KeyboardPage::english : KeyboardPage::russian);
      case KeyAction::digits: return select(page_ == KeyboardPage::digits ? KeyboardPage::english : KeyboardPage::digits);
      case KeyAction::symbols: return select(page_ == KeyboardPage::symbols ? KeyboardPage::english : KeyboardPage::symbols);
      case KeyAction::shift:
        if (page_ != KeyboardPage::english && page_ != KeyboardPage::russian) return false;
        shift_ = !shift_;
        return true;
      default: return false;
    }
  }

 private:
  KeyboardPage initialPage() const { return mode_ == KeyboardMode::pairing ? KeyboardPage::hex : KeyboardPage::english; }
  static bool continuation(char byte) { return (uint8_t(byte) & 0xc0) == 0x80; }

  bool select(KeyboardPage page) {
    if (mode_ == KeyboardMode::pairing) return false;
    page_ = page;
    shift_ = false;
    return true;
  }

  bool left() {
    if (cursor_ == 0) return false;
    do { --cursor_; } while (cursor_ && continuation(text_[cursor_]));
    return true;
  }

  bool insert(char32_t rune) {
    const bool pairing = mode_ == KeyboardMode::pairing;
    if (pairing) {
      if (rune >= U'A' && rune <= U'F') rune += 32;
      if (!(rune >= U'0' && rune <= U'9') && !(rune >= U'a' && rune <= U'f')) return false;
    }
    char bytes[4]{};
    const auto size = encodeKeyboardRune(rune, bytes);
    if (!size || used_ + size > (pairing ? 12 : maxBytes)) return false;
    std::memmove(text_.data() + cursor_ + size, text_.data() + cursor_, used_ - cursor_);
    std::memcpy(text_.data() + cursor_, bytes, size);
    used_ += size;
    cursor_ += size;
    shift_ = false;
    return true;
  }

  KeyboardMode mode_;
  KeyboardPage page_;
  std::array<char, maxBytes> text_{};
  size_t used_ = 0;
  size_t cursor_ = 0;
  bool shift_ = false;
};

constexpr int keyboardOrigin(Orientation orientation) {
  return (logicalHeight(orientation) - panelHeight) / 2;
}

template <typename Visitor>
void keyboardKeys(Orientation orientation, KeyboardPage page, Visitor visit) {
  static constexpr std::array<std::u32string_view, 3> english{U"qwertyuiop", U"asdfghjkl", U"zxcvbnm"};
  static constexpr std::array<std::u32string_view, 3> russian{U"йцукенгшщзх", U"фывапролджэ", U"ячсмитьбюъё"};
  static constexpr std::array<std::u32string_view, 3> digits{U"1234567890", U"-/:;()$&@\"", U".,?!'+=*%#"};
  static constexpr std::array<std::u32string_view, 3> symbols{U"[]{}<>|\\~", U"`_^$%#:;", U"+-=*/&@!"};
  static constexpr std::array<std::u32string_view, 4> hex{U"0123", U"4567", U"89ab", U"cdef"};
  static constexpr Key modes[]{{KeyAction::language}, {KeyAction::digits}, {KeyAction::symbols},
                                {KeyAction::shift}, {KeyAction::character, U' '}};
  static constexpr Key commands[]{{KeyAction::cancel}, {KeyAction::left}, {KeyAction::right},
                                   {KeyAction::erase}, {KeyAction::enter}};
  constexpr int gutter = eink::margin / 2;
  constexpr int gap = 4;
  constexpr int pitch = 54;
  const int width = logicalWidth(orientation) - 2 * gutter;
  const int top = keyboardOrigin(orientation) + panelHeight - gutter - pitch * 5;
  const auto cell = [width, top](int row, int column, int count) {
    const int left = gutter + width * column / count;
    return Rect{left, top + pitch * row, gutter + width * (column + 1) / count - left - gap, pitch - gap};
  };
  const auto draw = [&](const auto& rows) {
    for (size_t row = 0; row < rows.size(); ++row) {
      for (size_t i = 0; i < rows[row].size(); ++i) {
        visit(cell(int(row), int(i), int(rows[row].size())), Key{KeyAction::character, rows[row][i]});
      }
    }
  };
  switch (page) {
    case KeyboardPage::english: draw(english); break;
    case KeyboardPage::russian: draw(russian); break;
    case KeyboardPage::digits: draw(digits); break;
    case KeyboardPage::symbols: draw(symbols); break;
    case KeyboardPage::hex: draw(hex); break;
  }
  for (int i = 0; i < 5; ++i) {
    if (page != KeyboardPage::hex) visit(cell(3, i, 5), modes[i]);
    visit(cell(4, i, 5), commands[i]);
  }
}

inline Key keyboardTap(Orientation orientation, KeyboardPage page, Point point) {
  Key hit;
  keyboardKeys(orientation, page, [&](Rect box, Key key) {
    if (point.x >= box.x && point.x < box.x + box.width && point.y >= box.y && point.y < box.y + box.height) hit = key;
  });
  return hit;
}

}  // namespace pocket
