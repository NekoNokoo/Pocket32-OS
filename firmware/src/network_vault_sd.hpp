#pragma once

#include <memory>

#include "network_vault_crypto.hpp"

namespace pocket {

enum class VaultJobState { idle, working, ready, failed };

class NetworkVault {
 public:
  NetworkVault();
  ~NetworkVault();
  void mount(size_t hostSlot);
  void lock();
  bool exists() const { return exists_; }
  bool active() const { return sequence_ != 0; }
  bool available() const { return mounted_; }
  bool begin(std::string_view phrase, bool open, const VaultSalt& salt = {});
  VaultJobState jobState() const;
  const VaultCredentials* opened() const;
  void finish(bool applyOpened);
  // Called only with RF entropy available and the application model lock held.
  bool save(const NetworkSettings& network, std::string_view token, int64_t clockUtc);

 private:
  struct Job;
  static void runJob(void* data);
  std::unique_ptr<Job> job_;
  VaultKey key_{};
  VaultSalt salt_{};
  uint64_t sequence_{};
  size_t activeSlot_{};
  size_t hostSlot_{};
  bool exists_{};
  bool mounted_{};
};

}  // namespace pocket
