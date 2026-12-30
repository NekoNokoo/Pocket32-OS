#include "x4pro_hal.hpp"
#include "diagnostic_backup.hpp"
#include "diagnostic_trial.hpp"

#include <Arduino.h>
#include <esp_heap_caps.h>

#include <array>
#include <new>

#include <pocket32/diagnostic.hpp>
#include <pocket32/input.hpp>
#include <pocket32/trial.hpp>

namespace {
using namespace pocket;

struct Frames {
  MonoFrame drawing;
  MonoFrame submitted;
};

X4ProHal board;
DiagnosticState diagnostics;
std::array<ButtonGestures, buttonCount> buttons;
RefreshPlanner refresh(1200, eink::fullAfter);
Frames* frames = nullptr;
bool changed = true;
Rect dirty;
Orientation lastOrientation = diagnostics.orientation;

constexpr std::array<const char*, buttonCount> buttonNames{"left", "right", "home", "power"};

void reportButton(size_t index, Gesture gesture, bool allowRestart) {
  if (gesture == Gesture::none) return;
  const char* name = gesture == Gesture::shortPress ? "short" :
                     gesture == Gesture::longPress ? "long" : "double";
  Serial.printf("Button %s %s\n", buttonNames[index], name);
  const auto button = static_cast<Button>(index);
  if (button == Button::home && gesture == Gesture::shortPress) {
    diagnostics.orientation = diagnostics.orientation == Orientation::portrait
                                  ? Orientation::landscape : Orientation::portrait;
  }
  if (button == Button::power && gesture == Gesture::longPress && allowRestart) {
    ESP.restart();
  }
  diagnostics.lastButton = button;
  changed = true;
}
}  // namespace

void setup() {
  BoardConfig::holdPowerRails();
  diagnostics.trialStage = trialResult.stage;
  diagnostics.returnArmed = trialResult.armed;
  diagnostics.backedUp = trialResult.stock && backupDiagnosticApp(trialResult.stock, trialResult.length);
  Serial.begin(115200);
  Serial.printf("Pocket32 diagnostic target=xteink_x4_pro esp32s3 flash=%lu psram=%lu\n",
                static_cast<unsigned long>(ESP.getFlashChipSize()), static_cast<unsigned long>(ESP.getPsramSize()));
  if (!board.begin()) {
    Serial.println("Display buffer or geometry unavailable");
    return;
  }

  void* memory = heap_caps_malloc(sizeof(Frames), MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT);
  if (!memory) memory = heap_caps_malloc(sizeof(Frames), MALLOC_CAP_INTERNAL | MALLOC_CAP_8BIT);
  if (!memory) {
    Serial.println("Frame allocation failed");
    return;
  }
  frames = new (memory) Frames;
}

void loop() {
  if (!frames) {
    delay(1000);
    return;
  }
  const auto state = board.pollInput();
  static bool initial = true;
  if (initial) {
    for (size_t i = 0; i < buttons.size(); ++i) buttons[i].discard(state.down[i]);
    initial = false;
  }
  const bool allowRestart = trial::restartAllowed(diagnostics.returnArmed,
      state.down[size_t(Button::left)], state.down[size_t(Button::right)]);
  const uint32_t now = millis();
  for (size_t i = 0; i < buttons.size(); ++i) {
    const auto events = buttons[i].update(state.down[i], now);
    reportButton(i, events.first, allowRestart);
    reportButton(i, events.second, allowRestart);
  }
  if (state.panel) {
    const auto first = fromNative(state.panel->first, diagnostics.orientation);
    const auto last = fromNative(state.panel->last, diagnostics.orientation);
    Serial.printf("Touch %s %d,%d -> %d,%d\n", state.panel->swipe ? "swipe" : "tap",
                  first.x, first.y, last.x, last.y);
    diagnostics.lastNativeTouch = state.panel->last;
    changed = true;
  }

  if (frames && changed) {
    renderDiagnostic(frames->drawing, diagnostics);
    dirty = frames->drawing.changedRegion(frames->submitted);
    changed = false;
  }
  if (frames && board.ready()) {
    const bool rotated = diagnostics.orientation != lastOrientation;
    const auto mode = refresh.next(dirty, now, rotated, board.acceptsWindows());
    if (mode != RefreshKind::none) {
      board.present(frames->drawing, mode, dirty);
      frames->submitted = frames->drawing;
      refresh.presented(mode, millis());
      lastOrientation = diagnostics.orientation;
      dirty = {};
    }
  }
  delay(10);
}
