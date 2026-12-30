#pragma once

#include <pocket32/profile.hpp>
#include <pocket32/quick_settings.hpp>

namespace pocket {

class Keyboard;

struct KeyboardPrompt {
  std::string_view title;
  std::string_view hint;
  std::optional<bool> ready;
};

struct LogicalCPUReading {
  LogicalCPU cpu;
  uint8_t percent;
  bool operator==(const LogicalCPUReading& other) const { return cpu == other.cpu && percent == other.percent; }
};

struct MediaReading {
  std::array<char, 385> title{}, artist{}, album{}, source{};
  std::array<char, 81> coverId{};
  std::array<uint8_t, 2048> cover{};
  int position = -1, duration = -1;
  bool playing = false;
};
using History = std::array<std::array<float, 32>, metricSources.size()>;
struct ScreenReadings {
  std::array<std::optional<double>, metricSources.size()> metrics{};
  std::string_view localTime;
  bool online = false;
  bool mock = false;
  std::string_view notice;
  std::array<char, 12> updatedAt{};
  bool stale = false;
  bool sampleMock = false;
  // This view borrows the session's cache until the next telemetry update.
  const LogicalCPUReading* logicalCPUs = nullptr;
  size_t logicalCPUCount = 0;
  BatteryReading battery{};
  const MediaReading* media = nullptr;
  const History* history = nullptr;
  bool wifi = false;
  int utcOffsetMinutes = 0;
  int weekday = -1, month = 0, day = 0;
  uint32_t now = 0;
  bool incremental = false;
  uint32_t* nextRefresh = nullptr;
};

Rect profileHomeButton(const Profile& profile, size_t pageIndex);
bool renderProfile(MonoFrame& frame, const Profile& profile, size_t pageIndex, const ScreenReadings& readings,
                   uint8_t* imageScratch = nullptr, size_t scratchSize = 0, bool systemHome = false);
void renderSleepScreen(MonoFrame& frame, Orientation orientation);
void renderQuickSettings(MonoFrame& frame, Orientation orientation, const QuickSettings& settings,
                         BatteryReading battery, bool pairingAvailable = false, const EinkSettings* draft = nullptr,
                         bool saveError = false, const PowerSettings* powerDraft = nullptr);
void renderKeyboard(MonoFrame& frame, Orientation orientation, const Keyboard& keyboard, KeyboardPrompt prompt = {});

}  // namespace pocket
