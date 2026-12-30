#pragma once

#include <atomic>
#include <memory>
#include <mutex>

#include <pocket32/device_session.hpp>
#include <pocket32/network_vault.hpp>

namespace pocket {

class ProfileCache;
class OfflineProfiles;
class NetworkVault;
struct PreparedHost;

struct ConnectionView {
  std::string_view ssid;
  std::string_view host;
  uint16_t port;
};

class WifiBridge {
 public:
  WifiBridge(DeviceSession& session, std::mutex& mutex) : session_(session), mutex_(mutex) {}
  void useProfileCache(ProfileCache& cache, OfflineProfiles& archive) {
    cache_ = &cache;
    offlineProfiles_ = &archive;
  }
  bool configured() const { return configured_.load(); }
  bool wifiConnected() const {
    return configured_.load() && !suspended_.load() && !networkChange_.load() && wifiConnected_.load();
  }
  void useVault(NetworkVault& vault) { vault_ = &vault; }
  // Each of these operations is called with the model mutex held.
  bool canSaveVault() const;
  bool vaultPending() const { return vaultNeedsSave_; }
  bool saveVault();
  bool restoreVault(const VaultCredentials& credentials, int64_t rtc);
  bool canStartCardSetup() const;
  bool startCardSetup(const NetworkSettings& settings, std::string_view code, int64_t utc, bool (*syncClock)(int64_t));
  void disconnectHost();
  ConnectionView connectionView() const;
  bool updateWifi(std::string_view ssid, std::string_view password);
  bool updateAddress(std::string_view host, uint16_t port);
  bool renewPairingCode(std::string_view code);
  void setSuspended(bool suspended);
  bool radioOff() const { return radioOff_.load(); }
  void pollConsole(bool (*syncClock)(int64_t));

 private:
  static void runTask(void* self);
  void network();
  bool configure(std::string_view json, bool (*syncClock)(int64_t));
  bool start(std::unique_ptr<PreparedHost> next, std::string_view credential, bool token, int64_t epoch,
             bool (*syncClock)(int64_t) = nullptr);
  void applyNetworkChange();

  DeviceSession& session_;
  std::mutex& mutex_;
  ProfileCache* cache_ = nullptr;
  OfflineProfiles* offlineProfiles_ = nullptr;
  NetworkVault* vault_ = nullptr;
  bool vaultNeedsSave_ = false;
  std::array<char, 8192> line_{};
  std::atomic<bool> suspended_{false};
  std::atomic<bool> radioOff_{true};
  std::atomic<bool> wifiConnected_{false};
  std::atomic<bool> networkChange_{false};
  size_t length_ = 0;
  bool discard_ = false;
  std::atomic<bool> configured_{false};
  bool workerStarted_ = false;
  bool hostChange_ = false;
  char* frameBuffer_ = nullptr;
};

}  // namespace pocket
