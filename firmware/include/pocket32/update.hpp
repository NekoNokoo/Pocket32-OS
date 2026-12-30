#pragma once

#include <array>
#include <algorithm>
#include <cstddef>
#include <cstdint>
#include <string_view>

namespace pocket {

inline constexpr size_t updateHeaderSize = 124;
inline constexpr size_t updateSignedSize = 48;
inline constexpr size_t updateMaxSignature = 72;
inline constexpr uint32_t updateMaxImage = 0x7e0000;
inline constexpr size_t updateDescriptorOffset = 288;
inline constexpr size_t updateImagePrefixSize = updateDescriptorOffset + 12;
inline constexpr std::string_view updateMagic = "P32X4UP1";
inline constexpr std::string_view updateAppMagic = "P32X4WF1";

using UpdateHeader = std::array<uint8_t, updateHeaderSize>;
using UpdateHash = std::array<uint8_t, 32>;

enum class UpdateStatus {
  ready, staged, missing, untrusted, format, signature, capacity, older, incompatible, hash, readFailed,
  noSlot, existingFirmware, lowPower, changed, writeFailed, noOffer, downloadFailed, memory,
};

struct UpdateLimits {
  uint32_t currentRelease;
  uint32_t slotSize;
  uint16_t chipRevision;
};

struct UpdateInfo {
  uint32_t release = 0;
  uint32_t imageSize = 0;
  UpdateHash hash{};

  bool operator==(const UpdateInfo& other) const {
    return release == other.release && imageSize == other.imageSize && hash == other.hash;
  }
};

struct UpdateResult {
  UpdateStatus status;
  UpdateInfo info{};
};

class UpdateSource {
 public:
  virtual ~UpdateSource() = default;
  virtual uint32_t size() const = 0;
  virtual bool read(uint32_t offset, uint8_t* buffer, size_t count) = 0;
};

class UpdateCrypto {
 public:
  virtual ~UpdateCrypto() = default;
  virtual bool trusted() const = 0;
  virtual bool signature(const UpdateHeader& header, size_t signatureSize) = 0;
  virtual bool start() = 0;
  virtual bool add(const uint8_t* data, size_t count) = 0;
  virtual bool finish(UpdateHash& hash) = 0;
};

class UpdateSlot {
 public:
  virtual ~UpdateSlot() = default;
  virtual bool begin(uint32_t imageSize) = 0;
  virtual bool write(const uint8_t* data, size_t count) = 0;
  virtual bool finish() = 0;
  virtual bool activate() = 0;
  virtual void abort() = 0;
};

inline uint16_t readUpdate16(const uint8_t* bytes) {
  return uint16_t(bytes[0]) | (uint16_t(bytes[1]) << 8);
}

inline uint32_t readUpdate32(const uint8_t* bytes) {
  return uint32_t(readUpdate16(bytes)) | (uint32_t(readUpdate16(bytes + 2)) << 16);
}

inline uint32_t updateAppRelease(const uint8_t* image) {
  if (image[0] != 0xe9 || image[1] == 0 || image[1] > 16 || image[23] != 1 ||
      readUpdate16(image + 12) != 9 || readUpdate32(image + 32) != 0xabcd5432 ||
      readUpdate32(image + 28) < updateImagePrefixSize - 32 ||
      !std::equal(updateAppMagic.begin(), updateAppMagic.end(), image + updateDescriptorOffset)) return 0;
  return readUpdate32(image + updateDescriptorOffset + 8);
}

inline UpdateStatus transferUpdate(UpdateSource& source, UpdateCrypto& crypto, const UpdateInfo& info, UpdateSlot* slot) {
  if (!crypto.start()) return UpdateStatus::hash;
  std::array<uint8_t, 2048> buffer;
  for (uint32_t offset = 0; offset < info.imageSize;) {
    const auto count = std::min<size_t>(buffer.size(), info.imageSize - offset);
    if (!source.read(updateHeaderSize + offset, buffer.data(), count)) return UpdateStatus::readFailed;
    if (!crypto.add(buffer.data(), count)) return UpdateStatus::hash;
    if (slot && !slot->write(buffer.data(), count)) return UpdateStatus::writeFailed;
    offset += count;
  }
  UpdateHash digest;
  return crypto.finish(digest) && digest == info.hash ? UpdateStatus::ready : UpdateStatus::hash;
}

inline UpdateResult checkUpdateHeader(const UpdateHeader& header, UpdateCrypto& crypto, uint64_t packageSize,
                                      UpdateLimits limits) {
  if (!crypto.trusted()) return {UpdateStatus::untrusted};
  if (!std::equal(updateMagic.begin(), updateMagic.end(), header.begin())) return {UpdateStatus::format};
  const auto size = readUpdate32(header.data() + 12);
  if (size < updateImagePrefixSize + 32 || size > updateMaxImage ||
      packageSize != updateHeaderSize + size) return {UpdateStatus::format};
  const auto release = readUpdate32(header.data() + 8);
  if (release <= limits.currentRelease) return {UpdateStatus::older};
  if (size > limits.slotSize) return {UpdateStatus::capacity};
  const auto signatureSize = header[updateSignedSize];
  if (signatureSize == 0 || signatureSize > updateMaxSignature ||
      std::any_of(header.begin() + updateSignedSize + 1 + signatureSize, header.end(), [](uint8_t value) { return value != 0; }))
    return {UpdateStatus::format};
  if (!crypto.signature(header, signatureSize)) return {UpdateStatus::signature};
  UpdateInfo info{release, size};
  std::copy_n(header.begin() + 16, info.hash.size(), info.hash.begin());
  return {UpdateStatus::ready, info};
}

inline UpdateResult checkUpdate(UpdateSource& source, UpdateCrypto& crypto, UpdateLimits limits) {
  if (!crypto.trusted()) return {UpdateStatus::untrusted};
  UpdateHeader header;
  if (source.size() < header.size()) return {UpdateStatus::format};
  if (!source.read(0, header.data(), header.size())) return {UpdateStatus::readFailed};
  auto checked = checkUpdateHeader(header, crypto, source.size(), limits);
  if (checked.status != UpdateStatus::ready) return checked;
  std::array<uint8_t, updateImagePrefixSize> prefix;
  if (!source.read(updateHeaderSize, prefix.data(), prefix.size())) return {UpdateStatus::readFailed};
  if (updateAppRelease(prefix.data()) != checked.info.release || limits.chipRevision < readUpdate16(prefix.data() + 15) ||
      limits.chipRevision > readUpdate16(prefix.data() + 17)) return {UpdateStatus::incompatible};
  checked.status = transferUpdate(source, crypto, checked.info, nullptr);
  return checked;
}

inline UpdateStatus stageUpdate(UpdateSource& source, UpdateCrypto& crypto, UpdateSlot& slot,
                                UpdateLimits limits, const UpdateInfo& approved) {
  const auto inspection = checkUpdate(source, crypto, limits);
  if (inspection.status != UpdateStatus::ready) return inspection.status;
  if (!(inspection.info == approved)) return UpdateStatus::changed;
  if (!slot.begin(approved.imageSize)) return UpdateStatus::writeFailed;
  const auto result = transferUpdate(source, crypto, approved, &slot);
  if (result != UpdateStatus::ready) {
    slot.abort();
    return result;
  }
  if (!slot.finish() || !slot.activate()) return UpdateStatus::writeFailed;
  return UpdateStatus::staged;
}

}  // namespace pocket
