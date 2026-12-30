#include "diagnostic_backup.hpp"

#include <SDCardManager.h>
#include <algorithm>
#include <cstring>

namespace {
#ifdef POCKET32_WIFI_TRIAL
constexpr char tempPath[] = "/PREV.TMP";
constexpr char backupPath[] = "/PREV.BAK";
#else
constexpr char tempPath[] = "/XTOS.TMP";
constexpr char backupPath[] = "/XTOS.BAK";
#endif

// Keep both buffers off the Arduino loop stack. Compare against a second
// partition read, including the final partial sector and the image hash.
alignas(4) uint8_t flashBytes[4096];
alignas(4) uint8_t cardBytes[4096];

bool transfer(const esp_partition_t* slot, uint32_t length, const char* path, bool verify) {
  auto file = SdMan.open(path, verify ? O_RDONLY : O_WRONLY | O_CREAT | O_EXCL);
  if (!file) return false;
  bool ok = file.isFile() && (!verify || file.fileSize() == length);
  for (uint32_t offset = 0; ok && offset < length;) {
    const size_t count = std::min<size_t>(sizeof(flashBytes), length - offset);
    if (esp_partition_read(slot, offset, flashBytes, count) != ESP_OK) {
      ok = false;
      break;
    }
    if (verify) {
      ok = file.read(cardBytes, count) == int(count) && std::memcmp(cardBytes, flashBytes, count) == 0;
    } else {
      ok = file.write(flashBytes, count) == count;
    }
    offset += count;
  }
  return file.close() && ok;
}

bool save(const esp_partition_t* slot, uint32_t length) {
  if (SdMan.exists(backupPath)) return transfer(slot, length, backupPath, true);
  // SdFat rename creates its destination exclusively. Leave interrupted files
  // for inspection on the Mac; never remove a file found on the user's card.
  return transfer(slot, length, tempPath, false) && SdMan.syncFilesystem() &&
         transfer(slot, length, tempPath, true) && SdMan.rename(tempPath, backupPath) &&
         SdMan.syncFilesystem();
}
}  // namespace

bool backupDiagnosticApp(const esp_partition_t* slot, uint32_t length) {
  if (!slot || slot->type != ESP_PARTITION_TYPE_APP || slot->encrypted ||
      length == 0 || length > slot->size || !SdMan.begin()) return false;
  const bool saved = save(slot, length);
  return SdMan.shutdown() && saved;
}
