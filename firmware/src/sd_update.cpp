#include "sd_update.hpp"
#include "profile_cache_sd.hpp"
#include "update_crypto.hpp"

#include <Arduino.h>
#include <SDCardManager.h>
#include <esp_app_desc.h>
#include <esp_app_format.h>
#include <esp_chip_info.h>
#include <esp_flash_encrypt.h>
#include <esp_ota_ops.h>
#include <esp_secure_boot.h>
#include <update_build.hpp>

namespace pocket {
namespace {
struct UpdateDescriptor {
  std::array<char, 8> target;
  uint32_t release;
};
static_assert(sizeof(UpdateDescriptor) == 12);
static_assert(updateDescriptorOffset == sizeof(esp_image_header_t) + sizeof(esp_image_segment_header_t) + sizeof(esp_app_desc_t));
}  // namespace

extern "C" const UpdateDescriptor pocket32_update_descriptor __attribute__((section(".rodata_custom_desc"), used)) = {
    {'P', '3', '2', 'X', '4', 'W', 'F', '1'}, pocket32Release};

namespace {
constexpr char packagePath[] = "/pocket32-update.p32u";

class SDPackage final : public UpdateSource {
 public:
  SDPackage() : file_(SdMan.open(packagePath, O_RDONLY)) {}
  bool present() { return file_ && file_.isFile(); }
  uint32_t size() const override {
    const auto length = file_.fileSize();
    return length <= updateMaxImage + updateHeaderSize ? uint32_t(length) : 0;
  }
  bool read(uint32_t offset, uint8_t* buffer, size_t count) override {
    const bool ok = file_.seekSet(offset) && file_.read(buffer, count) == int(count);
    yield();
    return ok;
  }
 private:
  FsFile file_;
};

class InactiveSlot final : public UpdateSlot {
 public:
  explicit InactiveSlot(const esp_partition_t& partition) : partition_(partition) {}
  ~InactiveSlot() override { abort(); }
  bool begin(uint32_t bytes) override {
    active_ = esp_ota_begin(&partition_, bytes, &handle_) == ESP_OK;
    return active_;
  }
  bool write(const uint8_t* data, size_t count) override {
    return esp_ota_write(handle_, data, count) == ESP_OK;
  }
  bool finish() override {
    active_ = false; // esp_ota_end always frees the operation handle.
    return esp_ota_end(handle_) == ESP_OK;
  }
  bool activate() override { return esp_ota_set_boot_partition(&partition_) == ESP_OK; }
  void abort() override {
    if (active_) esp_ota_abort(handle_);
    active_ = false;
  }
 private:
  const esp_partition_t& partition_;
  esp_ota_handle_t handle_{};
  bool active_ = false;
};

bool appSlot(const esp_partition_t* slot) {
  return slot && slot->type == ESP_PARTITION_TYPE_APP &&
         (slot->subtype == ESP_PARTITION_SUBTYPE_APP_OTA_0 || slot->subtype == ESP_PARTITION_SUBTYPE_APP_OTA_1);
}

UpdateStatus existingSlotContents(const esp_partition_t& target) {
  std::array<uint8_t, 2048> bytes;
  for (uint32_t offset = 0; offset < target.size;) {
    const auto count = std::min<size_t>(bytes.size(), target.size - offset);
    if (esp_partition_read(&target, offset, bytes.data(), count) != ESP_OK) return UpdateStatus::noSlot;
    if (offset == 0 && updateAppRelease(bytes.data())) return UpdateStatus::ready;
    if (std::any_of(bytes.begin(), bytes.begin() + count, [](uint8_t byte) { return byte != 0xff; }))
      return UpdateStatus::existingFirmware;
    offset += count;
    yield();
  }
  return UpdateStatus::ready;
}

UpdateStatus targetSlot(const esp_partition_t*& target) {
#if CONFIG_BOOTLOADER_APP_ANTI_ROLLBACK
  return UpdateStatus::noSlot;
#endif
  if (esp_secure_boot_enabled() || esp_flash_encryption_enabled()) return UpdateStatus::noSlot;
  const auto* current = esp_ota_get_running_partition();
  const auto* boot = esp_ota_get_boot_partition();
  const auto* data = esp_partition_find_first(ESP_PARTITION_TYPE_DATA, ESP_PARTITION_SUBTYPE_DATA_OTA, nullptr);
  if (!appSlot(current) || !boot || !esp_partition_check_identity(current, boot) || !data || data->size < 8192 ||
      esp_ota_get_app_partition_count() != 2) return UpdateStatus::noSlot;
  target = esp_ota_get_next_update_partition(current);
  if (!appSlot(target) || target->subtype == current->subtype || target->encrypted) return UpdateStatus::noSlot;
  const auto end = [](const esp_partition_t* partition) { return uint64_t(partition->address) + partition->size; };
  const auto overlaps = [&end](const esp_partition_t* a, const esp_partition_t* b) {
    return a->address < end(b) && b->address < end(a);
  };
  const auto flash = ESP.getFlashChipSize();
  if (end(current) > flash || end(target) > flash || end(data) > flash || target->size < updateImagePrefixSize ||
      overlaps(current, target) || overlaps(current, data) || overlaps(target, data)) return UpdateStatus::noSlot;
  return existingSlotContents(*target);
}

UpdateLimits limits(const esp_partition_t& target) {
  esp_chip_info_t chip;
  esp_chip_info(&chip);
  return {installedUpdateRelease(), target.size, chip.revision};
}

bool sdReady() { return SdMan.ready() || SdMan.begin(); }
}  // namespace

uint32_t installedUpdateRelease() { return pocket32Release; }
bool hasUpdateTrust() { return !pocket32UpdateKey.empty(); }

UpdateResult inspectUpdateOffer(const UpdateHeader& header) {
  if (!hasUpdateTrust()) return {UpdateStatus::untrusted};
  const esp_partition_t* target = nullptr;
  const auto status = targetSlot(target);
  if (status != UpdateStatus::ready) return {status};
  ReleaseCrypto crypto(pocket32UpdateKey.data(), pocket32UpdateKey.size());
  const uint64_t size = uint64_t(readUpdate32(header.data() + 12)) + updateHeaderSize;
  return checkUpdateHeader(header, crypto, size, limits(*target));
}

UpdateResult inspectUpdateSource(UpdateSource& source) {
  if (!hasUpdateTrust()) return {UpdateStatus::untrusted};
  const esp_partition_t* target = nullptr;
  const auto status = targetSlot(target);
  if (status != UpdateStatus::ready) return {status};
  ReleaseCrypto crypto(pocket32UpdateKey.data(), pocket32UpdateKey.size());
  return checkUpdate(source, crypto, limits(*target));
}

UpdateStatus installUpdateSource(UpdateSource& source, const UpdateInfo& approved, bool powerReady) {
  if (!powerReady) return UpdateStatus::lowPower;
  const esp_partition_t* target = nullptr;
  const auto status = targetSlot(target);
  if (status != UpdateStatus::ready) return status;
  ReleaseCrypto crypto(pocket32UpdateKey.data(), pocket32UpdateKey.size());
  InactiveSlot slot(*target);
  return stageUpdate(source, crypto, slot, limits(*target), approved);
}

UpdateResult inspectSDUpdate() {
  if (!hasUpdateTrust()) return {UpdateStatus::untrusted};
  const std::lock_guard lock(sdStorageMutex());
  if (!sdReady()) return {UpdateStatus::readFailed};
  SDPackage source;
  return source.present() ? inspectUpdateSource(source) : UpdateResult{UpdateStatus::missing};
}

UpdateStatus installSDUpdate(const UpdateInfo& approved, bool powerReady) {
  if (!powerReady) return UpdateStatus::lowPower;
  const std::lock_guard lock(sdStorageMutex());
  if (!sdReady()) return UpdateStatus::readFailed;
  SDPackage source;
  return source.present() ? installUpdateSource(source, approved, powerReady) : UpdateStatus::missing;
}

void confirmUpdateBoot(bool healthy) {
#if !CONFIG_BOOTLOADER_APP_ANTI_ROLLBACK
  const auto* current = esp_ota_get_running_partition();
  esp_ota_img_states_t state{};
  if (!appSlot(current) || esp_ota_get_state_partition(current, &state) != ESP_OK || state != ESP_OTA_IMG_PENDING_VERIFY) return;
  if (healthy) {
    const auto result = esp_ota_mark_app_valid_cancel_rollback();
    Serial.println(result == ESP_OK ? "Pocket32: OTA boot confirmed" : "Pocket32: OTA confirmation failed");
  } else {
    if (esp_ota_mark_app_invalid_rollback_and_reboot() != ESP_OK) Serial.println("Pocket32: OTA rollback unavailable");
  }
#endif
}

void rebootIntoUpdate() { ESP.restart(); }

}  // namespace pocket
