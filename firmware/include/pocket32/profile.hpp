#pragma once

#include <array>
#include <optional>
#include <string_view>

#include <pocket32/graphics.hpp>
#include <pocket32/input.hpp>

struct yyjson_doc;
struct yyjson_alc;
struct yyjson_val;

namespace pocket {

inline constexpr int minWidgetFontSize = 10;
inline constexpr int maxWidgetFontSize = 64;

inline constexpr size_t maxProfileBytes = 96 * 1024 - 512;
inline constexpr size_t maxImageBytes = 48000;

enum class ProfileError { none, size, json, memory, structure, version, geometry, reference, asset };
enum class WidgetKind { text, metric, progress, action, page, image, clock, gauge, separator, status, media, history };
enum class MetricKey {
  none, cpu, ram, gpu, vram, ramTotal, ramUsed, ramAvailable, diskTotal, diskFree, diskRead, diskWrite,
  networkReceive, networkSend, networkLink, systemUptime, systemPower, systemBattery, cpuFrequency,
  cpuTemperature, cpuPackagePower, radeonTemperature, radeonHotSpot, radeonFrequency, radeonPackagePower, radeonFan,
  diskTemperature, systemDiskTemperature, readerBattery, volume, diskUsed, logicalCPU
};
enum class MetricUnit { percent, gib, mibPerSecond, link, minutes, power, mhz, celsius, watts, rpm };

// In MetricKey order starting at cpu. Also indexes ScreenReadings::metrics.
inline constexpr std::array metricSources{"cpu.percent", "ram.percent", "gpu.percent", "gpu.vram.percent",
                                          "ram.total.gib", "ram.used.gib", "ram.available.gib",
                                          "disk.system.total.gib", "disk.system.free.gib",
                                          "disk.system.read.mibps", "disk.system.write.mibps",
                                          "network.recv.mibps", "network.send.mibps", "network.link",
                                          "system.uptime.min", "system.power.state", "system.battery.percent",
                                          "cpu.frequency.mhz", "cpu.temperature.celsius", "cpu.package.watts",
                                          "gpu.radeon.temperature.celsius", "gpu.radeon.hotspot.celsius",
                                          "gpu.radeon.frequency.mhz", "gpu.radeon.package.watts", "gpu.radeon.fan.rpm",
                                          "disk.temperature.celsius", "disk.system.temperature.celsius", "reader.battery.percent", "audio.volume.percent", "disk.system.used.percent"};
constexpr MetricUnit metricUnit(MetricKey key) {
  if (key == MetricKey::systemBattery || key >= MetricKey::readerBattery) return MetricUnit::percent;
  if (key == MetricKey::cpuFrequency || key == MetricKey::radeonFrequency) return MetricUnit::mhz;
  if (key == MetricKey::cpuTemperature || key == MetricKey::radeonTemperature || key == MetricKey::radeonHotSpot ||
      key == MetricKey::diskTemperature || key == MetricKey::systemDiskTemperature)
    return MetricUnit::celsius;
  if (key == MetricKey::cpuPackagePower || key == MetricKey::radeonPackagePower) return MetricUnit::watts;
  if (key == MetricKey::radeonFan) return MetricUnit::rpm;
  if (key == MetricKey::systemPower) return MetricUnit::power;
  if (key == MetricKey::systemUptime) return MetricUnit::minutes;
  if (key == MetricKey::networkLink) return MetricUnit::link;
  if (key >= MetricKey::diskRead) return MetricUnit::mibPerSecond;
  return key >= MetricKey::ramTotal ? MetricUnit::gib : MetricUnit::percent;
}

struct LogicalCPU {
  uint16_t first, second;
  bool operator==(const LogicalCPU& other) const { return first == other.first && second == other.second; }
};

std::optional<LogicalCPU> parseLogicalCPUSource(std::string_view source);

struct PageView {
  std::string_view id;
  std::string_view title;
  size_t widgetCount;
  bool modern = false;
  std::string_view island{}, theme{};
  int indicators = 30;
  bool dots = false;
};

struct Style {
  std::string_view card{}, align{}, symbol{}, density{}, layout{};
  int radius = 17, stroke = 2, min = 0, max = 100, interval = 0;
  bool title = true, units = true;
};

inline int controlHeight(Rect box) { return std::clamp(box.height / 4, 40, 68); }
inline int controlCount(Rect box) { return box.height < 160 ? 2 : box.height >= 300 && box.width >= 300 ? 6 : 3; }
inline std::string_view mediaControl(Rect box, int column) {
  constexpr std::string_view actions[]{"media.previous",    "media.play_pause", "media.next",
                                       "media.volume_down", "media.mute",       "media.volume_up"};
  return actions[column + (controlCount(box) == 2)];
}

struct WidgetView {
  std::string_view id;
  std::string_view label;
  std::string_view target;
  std::string_view group;
  std::string_view icon;
  WidgetKind kind;
  MetricKey metric;
  Rect rect;
  LogicalCPU cpu{};
  int fontSize = 0;
  Style style{};
};

struct ImageView {
  int width;
  int height;
  size_t bytes;
};

struct PageInput {
  std::optional<size_t> page;
  std::string_view action;
};

class Profile {
 public:
  explicit Profile(const yyjson_alc* allocator = nullptr) : allocator_(allocator) {}
  ~Profile();
  Profile(const Profile&) = delete;
  Profile& operator=(const Profile&) = delete;

  // Views survive a failed load. A successful load replaces the backing document.
  ProfileError load(std::string_view json, bool builtIn = false);
  void clear();
  std::string_view id() const;
  std::string_view title() const;
  Orientation orientation() const;
  int refreshMs() const;
  size_t pageCount() const;
  std::optional<size_t> pageIndex(std::string_view id) const;
  std::optional<PageView> page(size_t index) const;
  std::optional<WidgetView> widget(size_t pageIndex, size_t widgetIndex) const;
  std::optional<ImageView> image(std::string_view id) const;
  bool decodeImage(std::string_view id, uint8_t* buffer, size_t size) const;

  bool overridesHomePress() const;
  PageInput button(size_t pageIndex, Button key, Gesture gesture) const;
  PageInput tap(size_t pageIndex, Point logical) const;
  PageInput swipe(size_t pageIndex, Point first, Point last) const;

 private:
  friend class DeviceSession;
  friend class ProfileCache;
  friend class OfflineProfiles;
  ProfileError adopt(yyjson_doc* document, yyjson_val* profile);

  bool builtIn_ = false;
  const yyjson_alc* allocator_;
  yyjson_doc* document_ = nullptr;
  yyjson_val* profile_ = nullptr;
};

}  // namespace pocket
