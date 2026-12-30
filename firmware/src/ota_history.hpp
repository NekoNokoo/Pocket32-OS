#pragma once

#include <pocket32/trial.hpp>
#include <esp_cpu.h>
#include <bootloader_common.h>
#include <esp_flash.h>
#include <esp_efuse.h>
#include <esp_flash_encrypt.h>
#include <esp_ota_ops.h>
#include <esp_secure_boot.h>

namespace pocket::trial {
inline bool readEntry(const esp_partition_t* data, unsigned i, esp_ota_select_entry_t& entry) {
  return esp_partition_read(data, 4096 * i, &entry, sizeof(entry)) == ESP_OK &&
         entry.crc == bootloader_common_ota_select_crc(&entry);
}

inline bool bootIs(const esp_partition_t* app) {
  const auto* boot = esp_ota_get_boot_partition();
  return boot && esp_partition_check_identity(app, boot);
}

struct History {
  const esp_partition_t* data = nullptr;
  const esp_partition_t* stock = nullptr;
  unsigned running = 2;
  unsigned current = 0;
  esp_ota_select_entry_t entries[2]{};
};

inline bool readHistory(History& history, uint8_t& stage) {
  stage = 1;
  uint32_t size = 0;
  if (esp_cpu_dbgr_is_attached() || esp_secure_boot_enabled() || esp_flash_encryption_enabled() ||
      esp_efuse_read_secure_version() != 0 ||
      esp_flash_get_size(nullptr, &size) != ESP_OK || size != 0x1000000 ||
      esp_ota_get_app_partition_count() != 2) return false;

  stage = 2;
  const auto* a = esp_partition_find_first(ESP_PARTITION_TYPE_APP, ESP_PARTITION_SUBTYPE_APP_OTA_0, nullptr);
  const auto* b = esp_partition_find_first(ESP_PARTITION_TYPE_APP, ESP_PARTITION_SUBTYPE_APP_OTA_1, nullptr);
  const auto* data = esp_partition_find_first(ESP_PARTITION_TYPE_DATA, ESP_PARTITION_SUBTYPE_DATA_OTA, nullptr);
  const auto* app = esp_ota_get_running_partition();
  if (!a || !b || !data || !app || a->encrypted || b->encrypted || data->encrypted ||
      !layout(a->address, a->size, b->address, b->size, data->address, data->size) ||
      !bootIs(app)) return false;
  const bool first = esp_partition_check_identity(a, app);
  if (!first && !esp_partition_check_identity(b, app)) return false;
  const auto* stock = first ? b : a;

  stage = 3;
  history.running = first ? 0 : 1;
  auto& entries = history.entries;
  if (!readEntry(data, 0, entries[0]) || !readEntry(data, 1, entries[1])) return false;
  const unsigned current = entries[1].ota_seq > entries[0].ota_seq;
  const auto& now = entries[current];
  const auto& old = entries[1 - current];
  if (!previous(first ? 0 : 1, now.ota_seq, now.ota_state, old.ota_seq, old.ota_state)) return false;

  history.data = data;
  history.stock = stock;
  history.current = current;
  return true;
}
}  // namespace pocket::trial
