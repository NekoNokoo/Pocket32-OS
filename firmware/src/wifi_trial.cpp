#include "diagnostic_backup.hpp"
#include "ota_history.hpp"
#include "sd_update.hpp"
#include <pocket32/wifi_trial.hpp>

#include <Arduino.h>
#include <esp_image_format.h>
#include <esp_wifi.h>

#if CONFIG_BOOTLOADER_APP_ANTI_ROLLBACK
#error The trial must not advance the secure version
#endif

// Slot verification and SD I/O run on the Arduino loop stack during setup.
SET_LOOP_TASK_STACK_SIZE(16384);

// Arduino runs before setup(). Leave the bootloader's trial state untouched
// and do not let Arduino try to repair or format a newer OEM NVS partition.
extern "C" bool verifyRollbackLater() { return true; }
extern "C" esp_err_t __wrap_esp_ota_mark_app_valid_cancel_rollback() { return ESP_ERR_NOT_SUPPORTED; }
extern "C" esp_err_t __wrap_nvs_flash_init() { return ESP_ERR_NOT_SUPPORTED; }
extern "C" esp_err_t __real_esp_wifi_init(const wifi_init_config_t*);
extern "C" esp_err_t __wrap_esp_wifi_init(const wifi_init_config_t* config) {
  if (!config) return ESP_ERR_INVALID_ARG;
  auto ramOnly = *config;
  ramOnly.nvs_enable = false;
  return __real_esp_wifi_init(&ramOnly);
}

namespace pocket {
trial::WifiTrial trial::inspectAndBackup() {
  static_assert(ESP_OTA_IMG_PENDING_VERIFY == 1);
  WifiTrial report;
  History history;
  uint8_t stage = 0;
  report.history = readHistory(history, stage);
  report.running = history.running;
  if (!report.canCopy()) return report;
  report.currentState = history.entries[history.current].ota_state;
  const auto* previous = history.stock;

  // Copy the entire preceding slot, even if a newer OEM descriptor or image
  // format is unknown to this IDF. Never treat a matching copy as boot proof.
  report.copied = backupDiagnosticApp(previous, previous->size);
  esp_app_desc_t desc{};
  if (esp_ota_get_partition_description(previous, &desc) == ESP_OK) {
    for (size_t i = 0; i < sizeof(desc.project_name) && desc.project_name[i]; ++i) {
      const auto c = desc.project_name[i];
      report.project[i] = c >= 32 && c <= 126 ? c : '?';
    }
  }
  esp_image_metadata_t image{};
  const esp_partition_pos_t pos{previous->address, previous->size};
  report.verified = esp_image_verify(ESP_IMAGE_VERIFY, &pos, &image) == ESP_OK &&
                    image.image.chip_id == ESP_CHIP_ID_ESP32S3 && image.image.hash_appended == 1 &&
                    image.image_len > 0 && image.image_len <= previous->size;
  return report;
}

// The trial does not link the installer or carry the production OTA marker.
// Deny both SD and network paths independently of UI and build-time keys.
bool hasUpdateTrust() { return false; }
uint32_t installedUpdateRelease() { return 0; }
UpdateResult inspectUpdateOffer(const UpdateHeader&) { return {UpdateStatus::untrusted}; }
UpdateResult inspectUpdateSource(UpdateSource&) { return {UpdateStatus::untrusted}; }
UpdateResult inspectSDUpdate() { return {UpdateStatus::untrusted}; }
UpdateStatus installUpdateSource(UpdateSource&, const UpdateInfo&, bool) { return UpdateStatus::untrusted; }
UpdateStatus installSDUpdate(const UpdateInfo&, bool) { return UpdateStatus::untrusted; }
void confirmUpdateBoot(bool) {}  // Keep the trial pending even on setup failure.
void rebootIntoUpdate() {}      // No staged update can exist in this build.
}  // namespace pocket
