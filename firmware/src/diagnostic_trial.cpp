#include "diagnostic_trial.hpp"
#include "ota_history.hpp"

#include <esp_core_dump.h>
#include <esp_image_format.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <cstring>

#if CONFIG_BOOTLOADER_APP_ANTI_ROLLBACK
#error This trial must not update secure version eFuses
#endif

DiagnosticTrial trialResult;

namespace {
void armReturn() {
  using namespace pocket::trial;
  History history;
  if (!readHistory(history, trialResult.stage)) return;
  const auto* stock = history.stock;
  const auto* data = history.data;
  const unsigned current = history.current;
  const auto& now = history.entries[current];
  const auto& old = history.entries[1 - current];

  trialResult.stage = 4;
  esp_app_desc_t desc{};
  if (esp_ota_get_partition_description(stock, &desc) != ESP_OK ||
      !stockProject({desc.project_name, strnlen(desc.project_name, sizeof(desc.project_name))})) return;
  trialResult.stage = 5;
  esp_image_metadata_t image{};
  const esp_partition_pos_t pos{stock->address, stock->size};
  if (esp_image_verify(ESP_IMAGE_VERIFY, &pos, &image) != ESP_OK ||
      image.image.chip_id != ESP_CHIP_ID_ESP32S3 || image.image.hash_appended != 1 ||
      !image.image_len || image.image_len > stock->size) return;
  trialResult = {stock, image.image_len, false, 6};

  // Invalidate only our own record. Setting the previous partition as NEW
  // would replace its confirmed state and could put XTOS itself on trial.
  if (!esp_ota_check_rollback_is_possible() || esp_ota_mark_app_invalid_rollback() != ESP_OK) return;
  trialResult.stage = 7;
  esp_ota_select_entry_t invalid{}, kept{};
  trialResult.armed = readEntry(data, current, invalid) && invalid.ota_seq == now.ota_seq &&
      invalid.ota_state == ESP_OTA_IMG_INVALID && readEntry(data, 1 - current, kept) &&
      std::memcmp(&old, &kept, sizeof(old)) == 0 && bootIs(stock);
}
}  // namespace

// Diagnostic only. Avoid Arduino automatic validation, NVS repair/erase and panic dumps.
extern "C" bool verifyRollbackLater() { return true; }
extern "C" esp_err_t __wrap_nvs_flash_init() { return ESP_ERR_NOT_SUPPORTED; }
extern "C" void __wrap_esp_core_dump_write(panic_info_t*) {}
extern "C" void __real_app_main();

extern "C" void __wrap_app_main() {
  // Image verification gets its own stack instead of the 4 KiB IDF main stack.
  if (xTaskCreatePinnedToCore([](void*) {
        armReturn();
        __real_app_main();
        vTaskDelete(nullptr);
      }, "trial", 12288, nullptr, 1, nullptr, 0) != pdPASS) {
    __real_app_main();  // expose unarmed status, never attempt a blind switch
  }
}
