#include "network_vault_sd.hpp"
#include "profile_cache_sd.hpp"

#include <FatLib/FatFormatter.h>
#include <SDCardManager.h>

#include <cstdlib>
#include <cstring>
#include <iostream>
#include <string>
#include <unordered_map>

namespace pocket {
std::mutex& sdStorageMutex() {
  static std::mutex mutex;
  return mutex;
}
}  // namespace pocket

namespace {
using namespace pocket;

constexpr auto directory = "/.pocket32";
constexpr auto primary = "/.pocket32/network-a.p32v";
constexpr auto backup = "/.pocket32/network-b.p32v";
constexpr auto phrase = "pocket fixture passphrase";

void check(bool ok, std::string_view message) {
  if (!ok) {
    std::cerr << message << '\n';
    std::exit(1);
  }
}

// Keep only written sectors. SdFat formats a real MBR and FAT32 layout on this device.
class Fat32Card final : public FsBlockDeviceInterface {
 public:
  Fat32Card() {
    Sector buffer{};
    FatFormatter formatter;
    check(formatter.format(this, buffer.data()), "format test card");
    remount();
  }

  ~Fat32Card() override { SdMan.volume.end(); }

  void remount() {
    SdMan.volume.end();
    SdMan.hideEntries = false;
    check(SdMan.volume.begin(this) && SdMan.volume.fatType() == 32, "mount FAT32 partition");
  }

  bool isBusy() override { return false; }
  Sector_t sectorCount() override { return 0x500000; }
  bool syncDevice() override { return true; }

  bool readSector(Sector_t sector, uint8_t* out) override {
    if (sector >= sectorCount()) return false;
    const auto it = sectors_.find(sector);
    if (it == sectors_.end()) std::fill_n(out, Sector{}.size(), uint8_t{0});
    else std::copy(it->second.begin(), it->second.end(), out);
    return true;
  }

  bool writeSector(Sector_t sector, const uint8_t* in) override {
    if (sector >= sectorCount()) return false;
    auto& saved = sectors_[sector];
    std::copy_n(in, saved.size(), saved.begin());
    return true;
  }

  bool readSectors(Sector_t sector, uint8_t* out, size_t count) override {
    for (size_t i = 0; i < count; ++i) {
      if (!readSector(sector + i, out + i * Sector{}.size())) return false;
    }
    return true;
  }

  bool writeSectors(Sector_t sector, const uint8_t* in, size_t count) override {
    for (size_t i = 0; i < count; ++i) {
      if (!writeSector(sector + i, in + i * Sector{}.size())) return false;
    }
    return true;
  }

 private:
  using Sector = std::array<uint8_t, 512>;
  std::unordered_map<Sector_t, Sector> sectors_;
};

void writeFixture(const char* path, const uint8_t* data, size_t size) {
  check(SdMan.ensureDirectoryExists(directory), "create vault directory");
  auto file = SdMan.volume.open(path, O_WRONLY | O_CREAT | O_EXCL);
  check(file.isFile() && file.write(data, size) == size && file.close(), "write fixture");
}

std::string storedBytes(const char* path) {
  auto file = SdMan.volume.open(path);
  check(file.isFile(), "open vault fixture");
  std::string bytes(file.fileSize(), '\0');
  check(file.read(bytes.data(), bytes.size()) == int(bytes.size()) && file.close(), "read vault fixture");
  return bytes;
}

bool save(NetworkVault& vault, char token) {
  NetworkSettings network{};
  std::strcpy(network.ssid, "Pocket lab");
  std::strcpy(network.password, "lab credential");
  std::strcpy(network.host, "192.168.1.20");
  std::strcpy(network.ca, "certificate fixture");
  network.port = 47323;
  network.pin.fill(0x9d);
  return vault.save(network, std::string(64, token), firstRtcEpoch + 60);
}

void checkUnlocked(char token) {
  NetworkVault vault;
  vault.mount(0);
  check(vault.begin(phrase, true) && vault.opened() && vault.opened()->token.front() == token,
        "unlock expected encrypted token after remount");
}

void retryInitialRecord(size_t bytesWritten) {
  Fat32Card card;
  VaultRecord record{};
  writeVaultHeader(record, vaultFirstSequence, {}, {});
  writeFixture(primary, record.data(), bytesWritten);
  card.remount();
  NetworkVault vault;
  vault.mount(0);
  check(!vault.exists() && vault.begin(phrase, false), "allow retry of interrupted first save");
  check(save(vault, 'a'), "finish and verify the first record");
  card.remount();
  checkUnlocked('a');
}

void preserveHiddenPrimary() {
  Fat32Card card;
  NetworkVault original;
  original.mount(0);
  check(original.begin(phrase, false) && save(original, 'a'), "seed valid vault");
  const auto originalBytes = storedBytes(primary);
  SdMan.hideEntries = true;
  NetworkVault stale;
  stale.mount(0);
  check(stale.begin("another fixture passphrase", false), "simulate a stale directory check");
  check(!save(stale, 'b') && storedBytes(primary) == originalBytes, "exclusive creation preserves the vault");
  card.remount();
  checkUnlocked('a');
}

void preserveBackupBesidePartial() {
  Fat32Card card;
  NetworkVault original;
  original.mount(0);
  check(original.begin(phrase, false) && save(original, 'a'), "seed valid backup");
  check(SdMan.volume.rename(primary, backup), "move valid record to backup");
  const auto backupBytes = storedBytes(backup);
  VaultRecord record{};
  writeVaultHeader(record, vaultFirstSequence, {}, {});
  writeFixture(primary, record.data(), vaultPrefixSize + sizeof(uint64_t));
  const auto partialBytes = storedBytes(primary);
  card.remount();
  NetworkVault restored;
  restored.mount(0);
  check(restored.exists() && !restored.begin(phrase, false), "backup blocks any new save");
  check(storedBytes(backup) == backupBytes && storedBytes(primary) == partialBytes,
        "backup and partial copy are preserved");
  checkUnlocked('a');
}

void preserveUnrecognizedPartial(uint64_t sequence, uint8_t version) {
  Fat32Card card;
  VaultRecord record{};
  writeVaultHeader(record, sequence, {}, {});
  record[vaultPrefixSize - 1] = version;
  writeFixture(primary, record.data(), vaultPrefixSize + sizeof(uint64_t));
  const auto originalBytes = storedBytes(primary);
  card.remount();
  NetworkVault vault;
  vault.mount(0);
  check(vault.exists() && !vault.begin(phrase, false) && storedBytes(primary) == originalBytes,
        "preserve a truncated record with an unexpected version or sequence");
}
}  // namespace

int main() {
  retryInitialRecord(0);
  retryInitialRecord(vaultPrefixSize + sizeof(uint64_t));
  preserveHiddenPrimary();
  preserveBackupBesidePartial();
  preserveUnrecognizedPartial(vaultFirstSequence + 1, vault_detail::prefix.back());
  preserveUnrecognizedPartial(vaultFirstSequence, vault_detail::prefix.back() + 1);
  std::cout << "FAT32 vault recovery and record preservation passed\n";
}
