#pragma once

#include <pocket32/profile_cache.hpp>
#include <pocket32/eink_settings.hpp>
#include <mutex>
#include <pocket32/power_settings.hpp>

namespace pocket {

std::mutex& sdStorageMutex();

class X4ProProfileStorage final : public ProfileCacheStorage {
 public:
  bool begin();
  PowerSettings loadPower();
  bool savePower(PowerSettings settings);
  EinkSettings loadEink();
  bool saveEink(EinkSettings settings);
  void host(size_t slot) { host_ = slot; }
  std::optional<size_t> read(size_t slot, char* data, size_t capacity) override;
  bool write(size_t slot, std::string_view header, std::string_view json, ProfileSlotWrite mode) override;

 private:
  size_t host_ = 0;
  bool settingsMounted_ = false;
  unsigned powerSlot_ = 1;
  uint32_t powerGeneration_ = 0;
  unsigned einkSlot_ = 1;
  uint32_t einkGeneration_ = 0;
};

}  // namespace pocket
