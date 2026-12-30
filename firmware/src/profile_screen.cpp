#include <pocket32/profile_font.hpp>
#include <pocket32/keyboard.hpp>
#include <pocket32/profile_screen.hpp>
#include <pocket32/shell.hpp>
#include <pocket32/utf8.hpp>
#include "../../design-system/generated/eink.h"

#include <pocket32/dashboard_font.hpp>
#include <pocket32/symbols.hpp>
#include <cmath>
#include <cstdio>

namespace pocket {
namespace {
using Text = std::string_view;

class Screen {
 public:
  Screen(MonoFrame& frame, Orientation orientation) : frame_(frame), orientation_(orientation) {}

  void fill(Rect box, bool black = true) { frame_.fill(box, orientation_, black); }

  void outline(Rect box) {
    constexpr auto stroke = eink::stroke;
    fill({box.x, box.y, box.width, stroke});
    fill({box.x, box.y + box.height - stroke, box.width, stroke});
    fill({box.x, box.y, stroke, box.height});
    fill({box.x + box.width - stroke, box.y, stroke, box.height});
  }

  void label(Text text, Rect clip, int scale = 1, bool ink = true) {
    if (clip.empty()) return;
    const int size = eink::labelSize * scale;
    drawLabel(text, clip, size, clip.y + (clip.height + size) / 2 - 3 * scale, ink);
  }

  void fittedLabel(Text text, Rect clip, int requested, bool ink = true) {
    if (text.empty() || clip.empty()) return;
    constexpr int lineHeight = profileFont::ascent + profileFont::descent;
    const int allowed = std::min(requested, clip.height * eink::labelSize / lineHeight);
    if (allowed == 0) return;
    const auto extent = measureText(text);
    const int naturalWidth = std::max(1, extent.width(eink::labelSize));
    const int size = extent.width(allowed) <= clip.width ? allowed :
        std::clamp(clip.width * eink::labelSize / naturalWidth, std::min(minWidgetFontSize, allowed), allowed);
    const int baseline = clip.y + (clip.height - scaleFont(lineHeight, size)) / 2 + scaleFont(profileFont::ascent, size);
    if (extent.width(size) <= clip.width) {
      drawLabel(text, clip, size, baseline, ink, -scaleFont(extent.left, size));
      return;
    }

    constexpr Text ellipsis = "…";
    const auto& suffix = lookup(0x2026);
    Text remaining = text;
    size_t kept = 0;
    TextExtent prefix;
    while (!remaining.empty()) {
      auto next = prefix;
      next.append(lookup(nextRune(remaining)));
      auto withSuffix = next;
      withSuffix.append(suffix);
      if (withSuffix.width(size) > clip.width) break;
      kept = text.size() - remaining.size();
      prefix = next;
    }
    auto withSuffix = prefix;
    withSuffix.append(suffix);
    const int inset = -scaleFont(withSuffix.left, size);
    drawLabel(text.substr(0, kept), clip, size, baseline, ink, inset);
    drawLabel(ellipsis, clip, size, baseline, ink, inset, prefix.advance);
  }

  bool fittedRows(Text text, Rect box, int requested, bool explicitSize, bool ink = true) {
    if (text.empty() || box.empty()) return false;
    constexpr int lineHeight = profileFont::ascent + profileFont::descent;
    const auto extent = measureText(text);
    const bool needsWrap = extent.width(minWidgetFontSize) > box.width;
    if (needsWrap || (explicitSize && extent.width(requested) > box.width)) {
      const int maximum = std::min(requested, box.height * eink::labelSize / (2 * lineHeight));
      for (int size = maximum; size >= minWidgetFontSize; --size) {
        if (!needsWrap && extent.width(size) <= box.width) break;
        const int rowHeight = (lineHeight * size + eink::labelSize - 1) / eink::labelSize;
        const int limit = box.height / rowHeight;
        if (limit < 2) continue;
        Text remaining = text;
        int rows = 0;
        while (rows < limit && !nextWrappedLine(remaining, box.width, size).empty()) ++rows;
        const bool cropped = !remaining.empty();
        if (rows == 0 || (cropped && (!needsWrap || size > minWidgetFontSize))) continue;
        Rect row{box.x, box.y + (box.height - rows * rowHeight) / 2, box.width, rowHeight};
        remaining = text;
        for (int index = 0; index < rows; ++index) {
          if (cropped && index + 1 == rows) fittedLabel(remaining, row, size, ink);
          else fittedLabel(nextWrappedLine(remaining, box.width, size), row, size, ink);
          row.y += rowHeight;
        }
        return true;
      }
    }
    return false;
  }

  void fittedText(Text text, Rect box, int requested, bool explicitSize, bool ink = true) {
    if (!fittedRows(text, box, requested, explicitSize, ink)) fittedLabel(text, box, requested, ink);
  }

 private:
  static int scaleFont(int pixels, int size) { return pixels * size / eink::labelSize; }

  struct TextExtent {
    int left = 0, right = 0, advance = 0;

    void append(const profileFont::Glyph& glyph) {
      left = std::min(left, advance + glyph.left);
      right = std::max(right, advance + glyph.left + glyph.width);
      advance += glyph.advance;
    }

    int width(int size) const {
      return scaleFont(std::max(right, advance), size) - scaleFont(left, size);
    }
  };

  static TextExtent measureText(Text text) {
    TextExtent extent;
    while (!text.empty()) extent.append(lookup(nextRune(text)));
    return extent;
  }

  static Text nextWrappedLine(Text& remaining, int width, int size) {
    while (!remaining.empty() && remaining.front() == ' ') remaining.remove_prefix(1);
    Text tail = remaining;
    size_t kept = 0, space = 0;
    TextExtent extent;
    while (!tail.empty()) {
      const auto rune = nextRune(tail);
      if (rune == ' ') space = kept;
      extent.append(lookup(rune));
      if (extent.width(size) > width) break;
      kept = remaining.size() - tail.size();
    }
    if (kept == 0) return {};
    if (kept < remaining.size() && space > 0) kept = space;
    Text row = remaining.substr(0, kept);
    remaining.remove_prefix(kept);
    while (!remaining.empty() && remaining.front() == ' ') remaining.remove_prefix(1);
    while (!row.empty() && row.back() == ' ') row.remove_suffix(1);
    return row;
  }

  void drawLabel(Text text, Rect clip, int size, int baseline, bool ink, int inset = 0, int pen = 0) {
    const int right = clip.x + clip.width;
    const int bottom = clip.y + clip.height;
    const int origin = clip.x + inset;
    while (!text.empty()) {
      const auto& glyph = lookup(nextRune(text));
      const int left = origin + scaleFont(pen + glyph.left, size);
      const int width = origin + scaleFont(pen + glyph.left + glyph.width, size) - left;
      const int top = baseline + scaleFont(glyph.top, size);
      const int height = baseline + scaleFont(glyph.top + glyph.height, size) - top;
      if (left + width > right) break;
      const int stride = (glyph.width + 7) / 8;
      for (int y = 0; y < height; ++y) {
        const int dstY = top + y;
        if (dstY < clip.y || dstY >= bottom) continue;
        const int row = y * glyph.height / height;
        for (int x = 0; x < width; ++x) {
          const int dstX = left + x;
          if (dstX < clip.x) continue;
          const int column = x * glyph.width / width;
          const auto value = profileFont::pixels[glyph.offset + stride * row + column / 8];
          if (value & (0x80 >> (column % 8))) fill({dstX, dstY, 1, 1}, ink);
        }
      }
      pen += glyph.advance;
    }
  }

 public:
  int textWidth(Text glyphs, int scale) const {
    const auto extent = measureText(glyphs);
    return std::max(extent.right, extent.advance) * scale;
  }

  void centerLabel(Text text, Rect clip, int scale, bool ink = true) {
    const auto inset = std::max(0, (clip.width - textWidth(text, scale)) / 2);
    clip.x += inset;
    clip.width -= inset;
    label(text, clip, scale, ink);
  }

  void capsule(Rect box, bool black) {
    const auto radius = std::min(box.width, box.height) / 2;
    for (int row = 0; row < box.height; ++row) {
      const auto end = std::min(row, box.height - 1 - row);
      const auto offset = std::max(0, radius - end - 1);
      const auto inset = radius - int(std::sqrt(radius * radius - offset * offset));
      fill({box.x + inset, box.y + row, box.width - 2 * inset, 1}, black);
    }
  }

  void image(Rect box, ImageView image, const uint8_t* bits, bool inverted = false) {
    const double scale = std::min(double(box.width) / image.width, double(box.height) / image.height);
    const int width = std::clamp(int(image.width * scale), 1, box.width);
    const int height = std::clamp(int(image.height * scale), 1, box.height);
    const int left = box.x + (box.width - width) / 2, top = box.y + (box.height - height) / 2;
    const int stride = (image.width + 7) / 8;
    fill({left, top, width, height}, inverted);
    for (int y = 0; y < height; ++y) {
      const int sourceRow = std::min((2 * y + 1) * image.height / (2 * height), image.height - 1);
      int runStart = -1;
      for (int x = 0; x <= width; ++x) {
        const int sourceX = (2 * x + 1) * image.width / (2 * width);
        const bool black = x < width && (bits[sourceRow * stride + sourceX / 8] & (0x80 >> (sourceX % 8)));
        if (black && runStart < 0) runStart = x;
        if (!black && runStart >= 0) {
          fill({left + runStart, top + y, x - runStart, 1}, !inverted);
          runStart = -1;
        }
      }
    }
  }

  void ring(Point center, int radius, int value) {
    const int thickInner = std::max(0, radius - (radius >= 26 ? 6 : 4));
    for (int y = -radius; y <= radius; ++y) {
      for (int x = -radius; x <= radius; ++x) {
        const int distance = x * x + y * y;
        if (distance > radius * radius || distance < thickInner * thickInner) continue;
        bool black = distance >= (radius - 1) * (radius - 1);
        if (!black && value > 0) {
          constexpr double pi = 3.141592653589793;
          const double angle = std::atan2(double(x), double(-y));
          const double fraction = angle < 0 ? (angle + 2 * pi) / (2 * pi) : angle / (2 * pi);
          black = fraction * 100 <= value;
        }
        if (black) fill({center.x + x, center.y + y, 1, 1});
      }
    }
  }

 private:
  static const profileFont::Glyph& lookup(uint32_t rune) {
    const auto* first = std::begin(profileFont::glyphs);
    const auto* last = std::end(profileFont::glyphs);
    const auto* it = std::lower_bound(first, last, rune, [](const auto& glyph, uint32_t value) {
      return glyph.rune < value;
    });
    return it != last && it->rune == rune ? *it : first['?' - ' '];
  }

  MonoFrame& frame_;
  Orientation orientation_;
};

std::optional<double> reading(const ScreenReadings& readings, const WidgetView& widget) {
  if (widget.metric == MetricKey::none) return std::nullopt;
  if (widget.metric == MetricKey::logicalCPU) {
    for (size_t i = 0; i < readings.logicalCPUCount; ++i) {
      const auto& item = readings.logicalCPUs[i];
      if (item.cpu == widget.cpu) return item.percent;
    }
    return std::nullopt;
  }
  return readings.metrics[static_cast<size_t>(widget.metric) - 1];
}

#include "dashboard.inc"

void paintWidget(Screen& screen, const WidgetView& widget, const ScreenReadings& readings,
                 const ImageView* icon = nullptr, const uint8_t* bits = nullptr) {
  const Rect box = widget.rect;
  const auto gap = std::min(eink::gap, box.width / 5);
  const auto contents = Rect{box.x + gap, box.y + 2, box.width - gap * 2, box.height - 4};
  const auto labelLine = Rect{contents.x, contents.y, contents.width, box.height / 2};
  const auto valueLine = Rect{contents.x, box.y + box.height / 2, contents.width, box.height / 2 - 2};
  const auto font = [&](int fallback = eink::labelSize) { return widget.fontSize ? widget.fontSize : fallback; };
  const int readingSize = font(box.height >= 92 ? eink::labelSize * 2 : eink::labelSize);
  const auto fitCaption = [&](Rect label) {
    const Rect rows{label.x, label.y, label.width, label.height - 2};
    if (!screen.fittedRows(widget.label, rows, font(), widget.fontSize != 0)) screen.fittedLabel(widget.label, label, font());
  };
  const auto sample = reading(readings, widget);
  const auto unit = metricUnit(widget.metric);
  const int value = sample && unit == MetricUnit::percent ? int(std::clamp(*sample, 0.0, 100.0)) : -1;
  char formatted[32] = "—";
  if (value >= 0) std::snprintf(formatted, sizeof(formatted), "%d%%", value);
  else if (sample && unit == MetricUnit::link) std::snprintf(formatted, sizeof(formatted), "%s",
                                                           *sample == 1 ? pocket::tr("Подключено") : pocket::tr("Отключено"));
  else if (sample && unit == MetricUnit::power) {
    const char* label = *sample == 2 ? pocket::tr("Заряжается") : (*sample == 1 ? pocket::tr("От сети") : pocket::tr("От батареи"));
    std::snprintf(formatted, sizeof(formatted), "%s", label);
  } else if (sample && unit == MetricUnit::minutes) {
    const auto minutes = static_cast<uint64_t>(*sample);
    const auto days = static_cast<unsigned long long>(minutes / 1440);
    const auto hours = static_cast<unsigned>(minutes / 60 % 24);
    const auto remainder = static_cast<unsigned>(minutes % 60);
    if (days) std::snprintf(formatted, sizeof(formatted), pocket::tr("%llu д %02u:%02u"), days, hours, remainder);
    else std::snprintf(formatted, sizeof(formatted), "%02u:%02u", hours, remainder);
  } else if (sample && (unit == MetricUnit::mhz || unit == MetricUnit::rpm)) {
    std::snprintf(formatted, sizeof(formatted), "%lu %s", static_cast<unsigned long>(*sample),
                  unit == MetricUnit::mhz ? pocket::tr("МГц") : pocket::tr("об/мин"));
  } else if (sample) {
    const char* suffix = pocket::tr("МиБ/с");
    if (unit == MetricUnit::gib) suffix = pocket::tr("ГиБ");
    if (unit == MetricUnit::celsius) suffix = "°C";
    if (unit == MetricUnit::watts) suffix = pocket::tr("Вт");
    std::snprintf(formatted, sizeof(formatted), "%.1f %s", *sample, suffix);
  }

  switch (widget.kind) {
    case WidgetKind::text:
      screen.fittedText(widget.label, box, font(box.height >= 48 ? eink::labelSize * 2 : eink::labelSize), widget.fontSize != 0);
      break;
    case WidgetKind::separator:
      screen.fill({contents.x, box.y + box.height / 2, contents.width, eink::stroke});
      break;
    case WidgetKind::action:
    case WidgetKind::page: {
      const bool solid = widget.kind == WidgetKind::action && readings.online;
      if (solid) screen.fill(box);
      else screen.outline(box);
      Rect text = contents;
      if (icon) {
        const int available = widget.label.empty() ? contents.width : contents.width / 3;
        const int side = std::max(1, std::min({32, box.height - 12, available}));
        const int left = contents.x + (widget.label.empty() ? (contents.width - side) / 2 : 0);
        screen.image({left, box.y + (box.height - side) / 2, side, side}, *icon, bits, solid);
        const int offset = side + std::min(gap, 6);
        text.x += offset;
        text.width -= offset;
      }
      screen.fittedText(widget.label, text, font(), widget.fontSize != 0, !solid);
      break;
    }
    case WidgetKind::clock:
    case WidgetKind::status: {
      Text content = readings.online ? pocket::tr("На связи") : pocket::tr("Нет связи");
      if (widget.kind == WidgetKind::clock) content = readings.localTime.empty() ? "—" : readings.localTime;
      screen.outline(box);
      if (box.height >= 56) fitCaption(labelLine);
      screen.fittedLabel(content, box.height >= 56 ? valueLine : contents, widget.kind == WidgetKind::clock ? readingSize : font());
      break;
    }
    case WidgetKind::metric:
      screen.outline(box);
      fitCaption(labelLine);
      screen.fittedLabel(formatted, valueLine, readingSize);
      break;
    case WidgetKind::progress: {
      screen.outline(box);
      fitCaption(labelLine);
      if (value < 0 || box.height < 56 || contents.width < 32) {
        screen.fittedLabel(formatted, valueLine, font());
      } else {
        const Rect track{contents.x, box.y + box.height - 14, contents.width, 8};
        screen.outline(track);
        if (value > 0) screen.fill({track.x + 2, track.y + 2, (track.width - 4) * value / 100, 4});
      }
      break;
    }
    case WidgetKind::gauge: {
      screen.outline(box);
      const int radius = std::min({box.height / 3, box.width / 6, 36});
      const int offset = radius * 2 + gap;
      const bool compact = contents.width - offset < 40;
      const Point center{compact ? box.x + box.width / 2 : contents.x + radius, box.y + box.height / 2};
      screen.ring(center, radius, value);
      if (compact) {
        const Rect caption{contents.x, contents.y, contents.width, center.y - radius - contents.y - 2};
        if (caption.height >= 2 * minWidgetFontSize) fitCaption(caption);
        if (value < 0) screen.fittedLabel("—", {center.x - 8, center.y - 10, 18, 20}, font());
      } else {
        fitCaption({labelLine.x + offset, labelLine.y, labelLine.width - offset, labelLine.height});
        screen.fittedLabel(formatted, {valueLine.x + offset, valueLine.y, valueLine.width - offset, valueLine.height}, readingSize);
      }
      break;
    }
    case WidgetKind::media:
    case WidgetKind::history:
    case WidgetKind::image:
      break;
  }
}
}  // namespace

void renderShell(MonoFrame& frame, Orientation orientation, const ShellNavigation& shell, const ShellReadings& readings) {
  frame.clear();
  Screen screen(frame, orientation);
  const auto section = shell.screen();
  const int w = logicalWidth(orientation) - 2 * eink::margin;
  const int h = logicalHeight(orientation);
  const bool home = section == ShellScreen::home;
  const bool hasHomeButton = !home && section != ShellScreen::recovery;
  screen.label(shellTitle(section), {eink::margin, 0, w - (hasHomeButton ? 120 : 0), 70}, home ? 2 : 1);
  screen.fill({eink::margin, 72, w, eink::stroke});

  const auto control = [&screen](Rect box, Text title, bool solid = false) {
    if (solid) screen.fill(box);
    else screen.outline(box);
    screen.centerLabel(title, box, 1, !solid);
  };

  if (home) {
    for (size_t i = 0; i < shellSections.size(); ++i)
      control(shellHomeTile(orientation, i), tr(shellSections[i].label.data()), i == 0);
  } else {
    if (hasHomeButton) control(shellHomeButton(orientation), pocket::tr("Домой"));
    screen.label(readings.subtitle, {eink::margin, 76, w, 40});
    for (size_t i = 0; i < readings.rowCount; ++i) {
      auto row = shellListRow(orientation, i);
      if (readings.list) screen.fill({row.x, row.y + row.height - 1, row.width, 1});
      if (readings.selected == i) {
        screen.fill({row.x, row.y + 6, 4, row.height - 12});
        row.x += 12;
        row.width -= 12;
      }
      screen.label(readings.rows[i], row);
    }
    const bool split = !readings.secondary.empty();
    if (!readings.primary.empty()) control(shellActionButton(orientation, split), readings.primary, true);
    if (split) control(shellActionButton(orientation, true, true), readings.secondary);
    if (readings.connectionControls) {
      control(shellConnectionButton(orientation, 0), "Wi-Fi");
      control(shellConnectionButton(orientation, 1), pocket::tr("Адрес"));
      control(shellConnectionButton(orientation, 2), pocket::tr("Код"));
    }
  }

  screen.fill({eink::margin, h - 66, w, eink::stroke});
  const auto pages = ShellNavigation::pages(readings.itemCount, orientation);
  if (readings.list && pages > 1) {
    if (shell.page() > 0) control(shellPageButton(orientation, false), pocket::tr("Назад"));
    if (shell.page() + 1 < pages) control(shellPageButton(orientation, true), pocket::tr("Далее"));
    char index[80]{};
    std::snprintf(index, sizeof(index), "%u / %u%s%.*s", unsigned(shell.page() + 1), unsigned(pages),
                  readings.footer.empty() ? "" : " · ", int(readings.footer.size()),
                  readings.footer.empty() ? "" : readings.footer.data());
    constexpr int inset = 116;
    screen.centerLabel(index, {eink::margin + inset, h - 59, w - 2 * inset, 44}, 1);
  } else {
    screen.label(readings.footer, {eink::margin, h - 59, w, 44});
  }
}

void renderSleepScreen(MonoFrame& frame, Orientation orientation) {
  frame.clear();
  Screen screen(frame, orientation);
  const auto width = logicalWidth(orientation) - eink::margin * 2;
  screen.centerLabel(pocket::tr("Режим сна"), {eink::margin, logicalHeight(orientation) / 2 - 40, width, 80}, 2);
}

void renderQuickSettings(MonoFrame& frame, Orientation orientation, const QuickSettings& settings, BatteryReading battery,
                         bool pairingAvailable, const EinkSettings* draft, bool saveError,
                         const PowerSettings* powerDraft) {
  frame.clear();
  Screen screen(frame, orientation);
  const auto width = logicalWidth(orientation) - eink::margin * 2;
  const auto button = [&screen](Rect box, Text label, bool primary = false, int scale = 2) {
    screen.capsule(box, true);
    const auto stroke = eink::stroke;
    if (!primary) screen.capsule({box.x + stroke, box.y + stroke, box.width - 2 * stroke, box.height - 2 * stroke}, false);
    screen.centerLabel(label, box, primary ? 1 : scale, !primary);
  };
  const auto row = [&screen, &button](SettingRow layout, Text label, uint8_t value) {
    screen.label(label, layout.label);
    button(layout.less, "-");
    button(layout.more, "+");
    char text[6]{};
    std::snprintf(text, sizeof(text), "%u%%", unsigned(value));
    screen.centerLabel(text, layout.value, 2);
  };
  const auto layout = settingsLayout(orientation);
  if (powerDraft) {
    const auto& cfg = *powerDraft;
    const auto boxes = powerLayout(orientation);
    screen.label(saveError ? pocket::tr("Ошибка записи microSD") : pocket::tr("Питание и сон"), {eink::margin, 0, width, 72}, saveError ? 1 : 2);
    char duration[32]{};
    std::snprintf(duration, sizeof(duration), pocket::tr("Сон через %u мин"), cfg.minutes);
    button(boxes.less, "-");
    button(boxes.more, "+");
    button(boxes.preset, cfg.minutes ? Text(duration) : Text(pocket::tr("Никогда")), false, 1);
    button(boxes.online, cfg.keepOnline ? pocket::tr("При связи с ПК: не спать") : pocket::tr("При связи с ПК: таймер"), cfg.keepOnline, 1);
    button(boxes.charging, cfg.keepCharging ? pocket::tr("При зарядке: не спать") : pocket::tr("При зарядке: таймер"), cfg.keepCharging, 1);
    if (cfg.keepOnline)
      button(boxes.disconnect, cfg.afterDisconnect ? pocket::tr("Без связи: таймер") : pocket::tr("Без связи: не спать"), cfg.afterDisconnect, 1);
    screen.fittedLabel(cfg.minutes ? pocket::tr("Нажмите на время для смены режима") : pocket::tr("Автосон отключён. Сон кнопкой Power"),
                       {eink::margin, 340, width, 50}, 18);
    button(layout.close, pocket::tr("Сохранить"), true);
    button(layout.home, pocket::tr("Назад"), false, 1);
    return;
  }
  if (draft) {
    const Text modes[]{pocket::tr("Качество"), pocket::tr("Баланс"), pocket::tr("Мониторинг ПК"), pocket::tr("Пользовательский")};
    screen.label(saveError ? pocket::tr("Ошибка записи microSD") : "E-Ink", {eink::margin, 0, width, 72}, saveError ? 1 : 2);
    button(layout.mode, modes[draft->mode], false, 1);
    const auto adjust = [&](SettingRow boxes, Text label, Text value) {
      screen.label(label, boxes.label);
      button(boxes.less, "-");
      button(boxes.more, "+");
      screen.centerLabel(value, boxes.value, 1);
    };
    char text[24]{};
    std::snprintf(text, sizeof(text), "%u", draft->fullAfter);
    adjust(layout.brightness, pocket::tr("До очистки (12-300)"), text);
    std::snprintf(text, sizeof(text), pocket::tr("%u мс"), draft->intervalMs);
    adjust(layout.warmth, pocket::tr("Интервал данных"), draft->intervalMs ? Text(text) : Text(pocket::tr("Из профиля")));
    button(layout.clear, pocket::tr("Очистить экран"), false, 1);
    button(layout.close, pocket::tr("Сохранить"), true);
    button(layout.home, pocket::tr("Назад"), false, 1);
    return;
  }
  screen.label(pocket::tr("Быстрые настройки"), {eink::margin, 0, width, 72}, 2);
  screen.fill({eink::margin, 74, width, eink::stroke});
  char percent[6] = "—";
  if (battery.percent) std::snprintf(percent, sizeof(percent), "%u%%", unsigned(*battery.percent));
  char status[64]{};
  std::snprintf(status, sizeof(status), pocket::tr("Заряд %s%s"), percent, battery.charging.value_or(false) ? pocket::tr(" · Заряжается") : "");
  screen.fittedLabel(status, {eink::margin, 86, width - 204, 40}, 19);
  button(layout.power, pocket::tr("Сон"), false, 1);

  button(layout.eink, "E-Ink", false, 1);
  row(layout.brightness, pocket::tr("Яркость"), settings.brightness());
  row(layout.warmth, pocket::tr("Доля тёплого света"), settings.warmth());
  if (pairingAvailable) {
    button(layout.wifi, "Wi-Fi", false, 1);
    button(layout.address, pocket::tr("Адрес Bridge"), false, 1);
    button(layout.pairing, pocket::tr("Код Bridge"), false, 1);
  }
  button(layout.close, pocket::tr("Готово"), true);
  button(layout.home, pocket::tr("Домой"), false, 1);
}

void renderKeyboard(MonoFrame& frame, Orientation orientation, const Keyboard& keyboard, KeyboardPrompt prompt) {
  frame.clear();
  Screen screen(frame, orientation);
  const int width = logicalWidth(orientation) - 2 * eink::margin;
  const int top = keyboardOrigin(orientation);
  const bool pairing = keyboard.page() == KeyboardPage::hex;
  const Text title = prompt.title.empty() ? (pairing ? pocket::tr("Код Bridge") : pocket::tr("Ввод")) : prompt.title;
  const Text hint = prompt.hint.empty() && pairing ? pocket::tr("12 знаков из Pocket Bridge") : prompt.hint;
  screen.label(title, {eink::margin, top, width, 72}, 2);
  screen.fill({eink::margin, top + 74, width, eink::stroke});

  const auto visible = keyboard.visible();
  auto text = visible.text();
  size_t cursor = visible.cursor;
  constexpr int textScale = 2;
  const Rect clip{eink::margin + 8, top + 91, width - 16, 50};
  while (cursor && screen.textWidth(text.substr(0, cursor), textScale) > clip.width - 6) {
    const auto size = text.size();
    nextRune(text);
    cursor -= size - text.size();
  }
  screen.outline({eink::margin, clip.y, width, clip.height});
  screen.label(text, clip, textScale);
  screen.fill({clip.x + screen.textWidth(text.substr(0, cursor), textScale), clip.y + 9, eink::stroke, 32});
  if (!hint.empty()) screen.label(hint, {eink::margin, top + 145, width, 37});

  keyboardKeys(orientation, keyboard.page(), [&](Rect box, Key key) {
    char bytes[4]{};
    Text label;
    switch (key.action) {
      case KeyAction::character:
        label = key.character == U' ' ? Text(pocket::tr("Пробел")) :
            Text(bytes, encodeKeyboardRune(keyboard.displayRune(key.character), bytes));
        break;
      case KeyAction::language: label = keyboard.page() == KeyboardPage::russian ? "EN" : pocket::tr("РУ"); break;
      case KeyAction::digits: label = "123"; break;
      case KeyAction::symbols: label = "#+="; break;
      case KeyAction::shift: label = "Shift"; break;
      case KeyAction::left: label = "<"; break;
      case KeyAction::right: label = ">"; break;
      case KeyAction::erase: label = pocket::tr("Удал."); break;
      case KeyAction::cancel: label = pocket::tr("Назад"); break;
      case KeyAction::enter: label = pocket::tr("Ввод"); break;
      default: break;
    }
    const bool solid = (key.action == KeyAction::enter && prompt.ready.value_or(keyboard.ready())) ||
                       (key.action == KeyAction::shift && keyboard.shifted());
    if (solid) screen.capsule(box, true);
    else screen.outline(box);
    screen.centerLabel(label, box, 1, !solid);
  });
}

Rect profileHomeButton(const Profile& profile, size_t pageIndex) {
  const auto page = profile.page(pageIndex);
  if (!page || page->modern) return {};
  const auto button = shellHomeButton(profile.orientation());
  for (size_t index = 0; index < page->widgetCount; ++index) {
    const auto rect = profile.widget(pageIndex, index)->rect;
    if (rect.x < button.x + button.width && button.x < rect.x + rect.width &&
        rect.y < button.y + button.height && button.y < rect.y + rect.height) return {};
  }
  return button;
}

bool renderProfile(MonoFrame& frame, const Profile& profile, size_t pageIndex, const ScreenReadings& readings,
                   uint8_t* imageScratch, size_t scratchSize, bool systemHome) {
  const auto page = profile.page(pageIndex);
  if (!page) return false;
  for (size_t i = 0; i < page->widgetCount; ++i) {
    const auto widget = profile.widget(pageIndex, i);
    const auto imageId = widget->kind == WidgetKind::image ? widget->target : widget->icon;
    if (imageId.empty()) continue;
    const auto image = profile.image(imageId);
    if (!image || !imageScratch || image->bytes > scratchSize) return false;
  }

  Screen screen(frame, profile.orientation());
  if (page->modern) return Dashboard(screen, readings).render(profile,*page,pageIndex,imageScratch,scratchSize);
  frame.clear();
  const int width = logicalWidth(profile.orientation());
  const int height = logicalHeight(profile.orientation());
  const int inner = width - eink::margin * 2;
  const auto home = systemHome ? profileHomeButton(profile, pageIndex) : Rect{};
  screen.label(page->title, {eink::margin, 0, inner - (home.empty() ? 0 : home.width + eink::gap), 72}, 2);
  if (!home.empty()) {
    screen.outline(home);
    screen.centerLabel(pocket::tr("Домой"), home, 1);
  }
  screen.fill({eink::margin, 74, inner, eink::stroke});
  screen.fill({eink::margin, height - 59, inner, eink::stroke});
  // Notices take priority over the local gauge. Keep the stale timestamp intact.
  int footerWidth = inner;
  const auto& battery = readings.battery;
  const bool charging = battery.charging.value_or(false);
  if (readings.notice.empty() && (battery.percent || charging)) {
    const int right = width - eink::margin;
    const int middle = height - (readings.stale ? 15 : 29);
    const int left = right - 40;
    screen.outline({left, middle - 10, 36, 20});
    screen.fill({left + 36, middle - 4, 4, 8});
    if (battery.percent) {
      const int level = std::min<int>(*battery.percent, 100);
      if (level > 0) screen.fill({left + 4, middle - 6, (level * 28 + 99) / 100, 12});
      char text[6]{};
      std::snprintf(text, sizeof(text), "%d%%", level);
      screen.centerLabel(text, {left - 64, middle - 13, 60, 26}, 1);
    }
    if (charging) {
      const int x = left - (battery.percent ? 82 : 22);
      for (int i = 0; i < 10; ++i) {
        screen.fill({x + 7 - i / 2, middle - 10 + i, 6, 1});
        screen.fill({x + 8 - i / 2, middle + i, 6, 1});
      }
      screen.fill({x + 2, middle - 1, 13, 2});
    }
    footerWidth -= 130;
  }
  Text status = readings.online ? pocket::tr("На связи") : pocket::tr("Нет связи");
  if (readings.mock) status = readings.online ? "Mock Mode" : pocket::tr("Нет связи · Mock Mode");
  if (readings.stale) {
    const auto stale = readings.online
        ? (readings.sampleMock ? pocket::tr("Данные устарели · Mock Mode") : pocket::tr("Данные устарели"))
        : (readings.sampleMock ? pocket::tr("Нет связи · Устарело · Mock Mode") : pocket::tr("Нет связи · Данные устарели"));
    screen.label(stale, {eink::margin, height - 56, inner, 27});
    char stamp[20]{};
    std::snprintf(stamp, sizeof(stamp), "%s UTC", readings.updatedAt.data());
    const int stampWidth = readings.notice.empty() ? footerWidth : (inner * 47) / 100;
    screen.label(stamp, {eink::margin, height - 28, stampWidth, 26});
    if (!readings.notice.empty())
      screen.label(readings.notice, {eink::margin + stampWidth + 6, height - 28, inner - stampWidth - 6, 26});
  } else {
    const int statusWidth = readings.notice.empty() ? footerWidth : (inner * 47) / 100;
    screen.label(status, {eink::margin, height - 56, statusWidth, 54});
    if (!readings.notice.empty())
      screen.label(readings.notice, {eink::margin + statusWidth + 6, height - 56, inner - statusWidth - 6, 54});
  }
  for (size_t i = 0; i < page->widgetCount; ++i) {
    const auto widget = profile.widget(pageIndex, i);
    const auto imageId = widget->kind == WidgetKind::image ? widget->target : widget->icon;
    if (imageId.empty()) {
      paintWidget(screen, *widget, readings);
      continue;
    }
    const auto image = profile.image(imageId);
    if (!image || !profile.decodeImage(imageId, imageScratch, scratchSize)) return false;
    if (widget->kind == WidgetKind::image) screen.image(widget->rect, *image, imageScratch);
    else paintWidget(screen, *widget, readings, &*image, imageScratch);
  }
  return true;
}

}  // namespace pocket
