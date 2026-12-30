#pragma once

#include <optional>

#include <pocket32/diagnostic_labels.hpp>
#include <pocket32/graphics.hpp>
#include <pocket32/input.hpp>
#include "../../../design-system/generated/eink.h"

namespace pocket {

struct DiagnosticState {
  Orientation orientation = Orientation::portrait;
  std::optional<Button> lastButton;
  std::optional<Point> lastNativeTouch;
  uint8_t trialStage = 0;
  bool returnArmed = false;
  bool backedUp = false;
};

inline void renderDiagnostic(MonoFrame& frame, const DiagnosticState& state) {
  const auto orientation = state.orientation;
  const int width = logicalWidth(orientation);
  const int height = logicalHeight(orientation);
  const int margin = eink::margin;
  const int stroke = eink::stroke;
  const int halfCross = 6;

  frame.clear();
  const auto fill = [&](Rect box) { frame.fill(box, orientation); };
  const auto cross = [&](Point point) {
    fill({point.x - halfCross, point.y, halfCross * 2 + 1, stroke});
    fill({point.x, point.y - halfCross, stroke, halfCross * 2 + 1});
  };
  for (const int x : {eink::gap, width - eink::gap - 1}) {
    for (const int y : {eink::gap, height - eink::gap - 1}) cross({x, y});
  }

  frame.blit({margin, margin}, labels::titleWidth, labels::titleHeight,
             labels::title, sizeof(labels::title), orientation);
  fill({margin, margin + eink::titleSize + eink::gap, width - margin * 2, stroke});

  const int statusY = margin + eink::titleSize + 2 * eink::gap;
  if (state.returnArmed) {
    frame.blit({margin, statusY}, labels::armedWidth, labels::armedHeight,
               labels::armed, sizeof(labels::armed), orientation);
  } else {
    frame.blit({margin, statusY}, labels::unsafeWidth, labels::unsafeHeight,
               labels::unsafe, sizeof(labels::unsafe), orientation);
    for (int i = 0; i < state.trialStage; ++i) {
      fill({margin + labels::unsafeWidth + eink::gap + i * 12, statusY + 6, 8, 8});
    }
  }
  const int backupY = statusY + eink::labelSize + eink::gap;
  if (state.backedUp) {
    frame.blit({margin, backupY}, labels::savedWidth, labels::savedHeight,
               labels::saved, sizeof(labels::saved), orientation);
  } else {
    frame.blit({margin, backupY}, labels::missingWidth, labels::missingHeight,
               labels::missing, sizeof(labels::missing), orientation);
  }

  struct Label {
    int width;
    int height;
    const uint8_t* bits;
    size_t bytes;
  };
  const std::array<Label, buttonCount> captions{{
      {labels::leftWidth, labels::leftHeight, labels::left, sizeof(labels::left)},
      {labels::rightWidth, labels::rightHeight, labels::right, sizeof(labels::right)},
      {labels::homeWidth, labels::homeHeight, labels::home, sizeof(labels::home)},
      {labels::powerWidth, labels::powerHeight, labels::power, sizeof(labels::power)},
  }};
  const int tileWidth = (width - margin * 2 - eink::gap) / 2;
  const int tileHeight = 62;
  const int gridTop = height / 2 + eink::gap;
  for (size_t i = 0; i < captions.size(); ++i) {
    const int x = margin + int(i % 2) * (tileWidth + eink::gap);
    const int y = gridTop + int(i / 2) * (tileHeight + eink::gap);
    fill({x, y, tileWidth, stroke});
    fill({x, y + tileHeight - stroke, tileWidth, stroke});
    fill({x, y, stroke, tileHeight});
    fill({x + tileWidth - stroke, y, stroke, tileHeight});
    const auto& caption = captions[i];
    frame.blit({x + eink::gap, y + (tileHeight - caption.height) / 2},
               caption.width, caption.height, caption.bits, caption.bytes, orientation);
    if (state.lastButton == static_cast<Button>(i)) {
      fill({x + tileWidth - eink::gap - 10, y + (tileHeight - 10) / 2, 10, 10});
    }
  }

  frame.blit({margin, height - margin - labels::rotateHeight},
             labels::rotateWidth, labels::rotateHeight, labels::rotate, sizeof(labels::rotate), orientation);

  if (state.lastNativeTouch) {
    const auto point = fromNative(*state.lastNativeTouch, orientation);
    frame.fill({point.x - 9, point.y - 9, 20, 20}, orientation, false);
    cross(point);
  }
}

}  // namespace pocket
