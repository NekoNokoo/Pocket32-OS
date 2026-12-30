#include "profile_cache_sd.hpp"

#include <SDCardManager.h>
#include <pocket32/host_slots.hpp>
#include <pocket32/sleep_image.hpp>
#include <cstdio>

namespace pocket {
namespace {
bool slotPath(size_t host, size_t slot, char (&path)[hostPathCapacity]) {
  if (slot >= sleepSlot) return connectionSlotPath(0, slot == sleepSlot ? "sleep-a.bin" : "sleep-b.bin", path);
  if (slot < 2) return connectionSlotPath(host, slot == 0 ? "profile-a.bin" : "profile-b.bin", path);
  const auto archive = slot - 2;
  char name[24]{};
  std::snprintf(name, sizeof(name), "archive-%02u-%c.bin", unsigned(archive / 2), archive % 2 ? 'b' : 'a');
  return connectionSlotPath(host, name, path);
}

constexpr const char* einkPaths[]{"/.pocket32/eink-a.bin", "/.pocket32/eink-b.bin"};

constexpr const char* powerPaths[]{"/.pocket32/power-a.bin", "/.pocket32/power-b.bin"};

using SettingsBytes = std::array<uint8_t, 16>;
template<class Record>
std::optional<Record> readSettings(const char* path, std::optional<Record> (*decode)(const SettingsBytes&)) {
  auto file = SdMan.open(path, O_RDONLY);
  if (!file) return std::nullopt;
  SettingsBytes bytes{};
  const bool valid = file.isFile() && file.fileSize() == bytes.size() &&
                     file.read(bytes.data(), bytes.size()) == int(bytes.size());
  if (!file.close() || !valid) return std::nullopt;
  return decode(bytes);
}

template<class Record>
auto loadSettings(const char* const* paths, unsigned& slot, uint32_t& generation,
                  std::optional<Record> (*decode)(const SettingsBytes&)) {
  const std::lock_guard lock(sdStorageMutex());
  const auto a = readSettings(paths[0], decode);
  const auto b = readSettings(paths[1], decode);
  slot = !a || (b && b->generation > a->generation) ? 1 : 0;
  const auto newest = (slot ? b : a).value_or(Record{});
  generation = newest.generation;
  return newest.settings;
}

template<class Settings, class Record>
bool saveSettings(const char* const* paths, unsigned& slot, uint32_t& generation, Settings settings,
                  SettingsBytes (*encode)(Settings, uint32_t), std::optional<Record> (*decode)(const SettingsBytes&)) {
  if (!settings.valid() || generation == UINT32_MAX) return false;
  const std::lock_guard lock(sdStorageMutex());
  if (!SdMan.ensureDirectoryExists("/.pocket32")) return false;
  const unsigned target = 1 - slot;
  const auto bytes = encode(settings, generation + 1);
  auto file = SdMan.open(paths[target], O_WRONLY | O_CREAT | O_TRUNC);
  if (!file) return false;
  const bool written = file.write(bytes.data(), bytes.size()) == bytes.size();
  if (!file.close() || !written || !SdMan.syncFilesystem()) return false;
  const auto verified = readSettings(paths[target], decode);
  if (!verified || encode(verified->settings, verified->generation) != bytes) return false;
  slot = target;
  ++generation;
  return true;
}
}  // namespace

std::mutex& sdStorageMutex() {
  static std::mutex mutex;
  return mutex;
}

bool X4ProProfileStorage::begin() {
  const std::lock_guard lock(sdStorageMutex());
  settingsMounted_ = SdMan.begin();
  return settingsMounted_;
}

EinkSettings X4ProProfileStorage::loadEink() {
  return loadSettings(einkPaths, einkSlot_, einkGeneration_, decodeEink);
}

bool X4ProProfileStorage::saveEink(EinkSettings settings) {
  return settingsMounted_ && saveSettings(einkPaths, einkSlot_, einkGeneration_, settings, encodeEink, decodeEink);
}

PowerSettings X4ProProfileStorage::loadPower() {
  return loadSettings(powerPaths, powerSlot_, powerGeneration_, decodePower);
}

bool X4ProProfileStorage::savePower(PowerSettings settings) {
  return settingsMounted_ && saveSettings(powerPaths, powerSlot_, powerGeneration_, settings, encodePower, decodePower);
}

std::optional<size_t> X4ProProfileStorage::read(size_t slot, char* data, size_t capacity) {
  if (slot >= sleepSlot + 2) return std::nullopt;
  char path[hostPathCapacity]{};
  if (!slotPath(host_, slot, path)) return std::nullopt;
  const std::lock_guard lock(sdStorageMutex());
  auto file = SdMan.open(path, O_RDONLY);
  if (!file) return std::nullopt;
  const auto size = file.fileSize();
  const bool read = file.isFile() && (size > capacity || file.read(data, size_t(size)) == int(size));
  if (!file.close() || !read) return std::nullopt;
  return size > capacity ? capacity + 1 : size_t(size);
}

bool X4ProProfileStorage::write(size_t slot, std::string_view header, std::string_view json, ProfileSlotWrite mode) {
  if (slot >= sleepSlot + 2) return false;
  char path[hostPathCapacity]{}, directory[hostPathCapacity]{};
  if (!slotPath(host_, slot, path) || !connectionSlotDirectory(host_, directory)) return false;
  const std::lock_guard lock(sdStorageMutex());
  if (!SdMan.ensureDirectoryExists("/.pocket32") || (slot < sleepSlot && host_ != 0 && !SdMan.ensureDirectoryExists(directory))) return false;
  auto file = SdMan.open(path, O_WRONLY | O_CREAT | (mode == ProfileSlotWrite::create ? O_EXCL : O_TRUNC));
  if (!file) return false;
  const bool written = file.write(header.data(), header.size()) == header.size() &&
                       file.write(json.data(), json.size()) == json.size();
  const bool closed = file.close();
  return written && closed && SdMan.syncFilesystem();
}

}  // namespace pocket
