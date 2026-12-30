#include "network_vault_sd.hpp"

#include <Arduino.h>
#include <SDCardManager.h>
#include <esp_random.h>
#include <mbedtls/platform_util.h>

#include <atomic>
#include <new>

#include <pocket32/host_slots.hpp>
#include "profile_cache_sd.hpp"

namespace pocket {
namespace {
constexpr const char* paths[]{"network-a.p32v", "network-b.p32v"};

enum class VaultCreationState { empty, interrupted, occupied };
enum class VaultWriteMode { create, resume, update };

template <typename File>
bool interruptedFirstRecord(File& file) {
  if (!file.isFile()) return false;
  const auto size = file.fileSize();
  if (size >= std::tuple_size_v<VaultRecord>) return false;
  if (size == 0) return true;
  std::array<uint8_t, vaultPrefixSize + sizeof(uint64_t)> expected{};
  std::copy(vault_detail::prefix.begin(), vault_detail::prefix.end(), expected.begin());
  vault_detail::writeInteger(expected.data() + vaultPrefixSize, vaultFirstSequence, sizeof(uint64_t));
  decltype(expected) prefix{};
  const auto count = size_t(std::min<uint64_t>(size, prefix.size()));
  return file.read(prefix.data(), count) == int(count) &&
         std::equal(prefix.begin(), prefix.begin() + count, expected.begin());
}

VaultCreationState vaultCreationState(size_t host) {
  char first[hostPathCapacity]{}, backup[hostPathCapacity]{};
  if (!connectionSlotPath(host, paths[0], first) || !connectionSlotPath(host, paths[1], backup) ||
      SdMan.exists(backup)) return VaultCreationState::occupied;
  if (!SdMan.exists(first)) return VaultCreationState::empty;
  auto file = SdMan.open(first, O_RDONLY);
  if (!file) return VaultCreationState::occupied;
  const bool interrupted = interruptedFirstRecord(file);
  return file.close() && interrupted ? VaultCreationState::interrupted : VaultCreationState::occupied;
}

bool readRecord(const char* path, VaultRecord& record) {
  auto file = SdMan.open(path, O_RDONLY);
  if (!file) return false;
  const bool read = file.isFile() && file.fileSize() == record.size() &&
                    file.read(record.data(), record.size()) == int(record.size());
  return file.close() && read;
}

bool readRecord(size_t host, size_t slot, VaultRecord& record) {
  char path[hostPathCapacity]{};
  if (!connectionSlotPath(host, paths[slot], path)) return false;
  const std::lock_guard lock(sdStorageMutex());
  return readRecord(path, record);
}

bool writeRecord(size_t host, size_t slot, const VaultRecord& record, VaultRecord& verified, VaultWriteMode mode) {
  char path[hostPathCapacity]{}, directory[hostPathCapacity]{};
  if (!connectionSlotDirectory(host, directory) || !connectionSlotPath(host, paths[slot], path)) return false;
  if (!SdMan.ensureDirectoryExists("/.pocket32") || (host != 0 && !SdMan.ensureDirectoryExists(directory))) return false;
  const auto flags = mode == VaultWriteMode::resume ? O_RDWR :
      O_WRONLY | O_CREAT | (mode == VaultWriteMode::create ? O_EXCL : O_TRUNC);
  auto file = SdMan.open(path, flags);
  if (!file) return false;
  // Verify the same file handle before writing over a truncated first record.
  if (mode == VaultWriteMode::resume && (!interruptedFirstRecord(file) || !file.seekSet(0))) {
    file.close();
    return false;
  }
  const bool written = file.write(record.data(), record.size()) == record.size();
  const bool closed = file.close();
  const bool saved = written && closed && SdMan.syncFilesystem() && readRecord(path, verified) && verified == record;
  if (!saved && mode == VaultWriteMode::create) SdMan.remove(path);
  return saved;
}

struct SecretCredentials {
  VaultCredentials value{};
  ~SecretCredentials() { mbedtls_platform_zeroize(&value, sizeof(value)); }
};
}  // namespace

struct NetworkVault::Job {
  std::atomic<VaultJobState> state{VaultJobState::working};
  std::array<char, vaultPassphraseMax> phrase{};
  size_t phraseLength = 0;
  bool open = false;
  size_t slot = 0;
  size_t host = 0;
  VaultHeader header{};
  VaultKey key{};
  SecretCredentials credentials;

  ~Job() {
    mbedtls_platform_zeroize(phrase.data(), phrase.size());
    mbedtls_platform_zeroize(key.data(), key.size());
  }
};

NetworkVault::NetworkVault() = default;
NetworkVault::~NetworkVault() { mbedtls_platform_zeroize(key_.data(), key_.size()); }

void NetworkVault::mount(size_t hostSlot) {
  const std::lock_guard lock(sdStorageMutex());
  mounted_ = true;
  hostSlot_ = hostSlot;
  exists_ = vaultCreationState(hostSlot_) == VaultCreationState::occupied;
}

void NetworkVault::lock() {
  mbedtls_platform_zeroize(key_.data(), key_.size());
  sequence_ = 0;
}

bool NetworkVault::begin(std::string_view phrase, bool open, const VaultSalt& salt) {
  if (!mounted_ || job_ || active() || exists_ != open || !validVaultPassphrase(phrase)) return false;
  job_.reset(new (std::nothrow) Job);
  if (!job_) return false;
  std::copy(phrase.begin(), phrase.end(), job_->phrase.begin());
  job_->phraseLength = phrase.size();
  job_->open = open;
  job_->host = hostSlot_;
  job_->header.salt = salt;
  // Run on the application core at idle priority. The scheduler keeps the UI and radio responsive.
  if (xTaskCreatePinnedToCore(runJob, "pocket-vault", 6144, job_.get(), tskIDLE_PRIORITY,
                             nullptr, ARDUINO_RUNNING_CORE) == pdPASS) return true;
  job_.reset();
  return false;
}

void NetworkVault::runJob(void* data) {
  auto& job = *static_cast<Job*>(data);
  const std::string_view phrase(job.phrase.data(), job.phraseLength);
  bool ready = false;
  if (!job.open) {
    ready = deriveVaultKey(phrase, job.header.salt, job.key);
  } else {
    std::unique_ptr<VaultRecord> record(new (std::nothrow) VaultRecord);
    VaultKey attemptedKey{};
    std::optional<VaultSalt> attemptedSalt;
    for (size_t slot = 0; record && slot < 2; ++slot) {
      if (!readRecord(job.host, slot, *record)) continue;
      const auto header = readVaultHeader(*record);
      if (!header || header->sequence <= job.header.sequence) continue;
      if (attemptedSalt != header->salt) {
        if (!deriveVaultKey(phrase, header->salt, attemptedKey)) continue;
        attemptedSalt = header->salt;
      }
      std::unique_ptr<SecretCredentials> candidate(new (std::nothrow) SecretCredentials);
      if (!candidate || !openVault(attemptedKey, *record, candidate->value)) continue;
      job.header = *header;
      job.slot = slot;
      job.key = attemptedKey;
      job.credentials.value = candidate->value;
      ready = true;
    }
    mbedtls_platform_zeroize(attemptedKey.data(), attemptedKey.size());
  }
  mbedtls_platform_zeroize(job.phrase.data(), job.phrase.size());
  job.state.store(ready ? VaultJobState::ready : VaultJobState::failed, std::memory_order_release);
  vTaskDelete(nullptr);
}

VaultJobState NetworkVault::jobState() const {
  return job_ ? job_->state.load(std::memory_order_acquire) : VaultJobState::idle;
}

const VaultCredentials* NetworkVault::opened() const {
  return jobState() == VaultJobState::ready && job_->open ? &job_->credentials.value : nullptr;
}

void NetworkVault::finish(bool applyOpened) {
  const auto state = jobState();
  if (state == VaultJobState::idle || state == VaultJobState::working) return;
  if (applyOpened && state == VaultJobState::ready && job_->open) {
    sequence_ = job_->header.sequence;
    salt_ = job_->header.salt;
    key_ = job_->key;
    activeSlot_ = job_->slot;
  }
  job_.reset();
}

bool NetworkVault::save(const NetworkSettings& network, std::string_view token, int64_t clockUtc) {
  const bool creating = jobState() == VaultJobState::ready && !job_->open && !exists_;
  if ((!active() && !creating) || token.size() != 64) return false;
  std::unique_ptr<VaultRecord> record(new (std::nothrow) VaultRecord);
  std::unique_ptr<VaultRecord> verified(new (std::nothrow) VaultRecord);
  std::unique_ptr<SecretCredentials> writable(new (std::nothrow) SecretCredentials);
  if (!record || !verified || !writable) return false;
  std::array<uint64_t, 2> sequences{};
  if (!creating) {
    for (size_t slot = 0; slot < sequences.size(); ++slot) {
      if (readRecord(hostSlot_, slot, *verified)) {
        sequences[slot] = verifiedVaultSequence(key_, salt_, *verified, writable->value);
      }
    }
  }
  const auto plan = planVaultWrite(sequence_, activeSlot_, sequences);
  if (!plan) return false;
  writable->value.network = network;
  std::copy(token.begin(), token.end(), writable->value.token.begin());
  writable->value.savedUtc = clockUtc;
  VaultHeader header{plan->sequence, creating ? job_->header.salt : salt_, {}};
  esp_fill_random(header.nonce.data(), header.nonce.size());
  const auto& key = creating ? job_->key : key_;
  const auto target = plan->slot;
  if (!sealVault(key, header, writable->value, *record)) return false;
  {
    const std::lock_guard lock(sdStorageMutex());
    auto mode = VaultWriteMode::update;
    if (creating) {
      const auto state = vaultCreationState(hostSlot_);
      exists_ = state == VaultCreationState::occupied;
      if (exists_) return false;
      mode = state == VaultCreationState::interrupted ? VaultWriteMode::resume : VaultWriteMode::create;
    }
    if (!writeRecord(hostSlot_, target, *record, *verified, mode)) return false;
  }
  if (creating) {
    key_ = key;
    salt_ = header.salt;
  }
  activeSlot_ = target;
  sequence_ = header.sequence;
  exists_ = true;
  return true;
}

}  // namespace pocket
