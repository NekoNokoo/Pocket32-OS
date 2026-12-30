#pragma once

#include <pocket32/network_vault.hpp>

namespace pocket {

bool deriveVaultKey(std::string_view phrase, const VaultSalt& salt, VaultKey& key);
bool sealVault(const VaultKey& key, const VaultHeader& header, VaultCredentials& credentials, VaultRecord& record);
bool openVault(const VaultKey& key, const VaultRecord& record, VaultCredentials& credentials);
uint64_t verifiedVaultSequence(const VaultKey& key, const VaultSalt& salt, const VaultRecord& record,
                               VaultCredentials& scratch);

struct VaultWritePlan {
  size_t slot;
  uint64_t sequence;
};

std::optional<VaultWritePlan> planVaultWrite(uint64_t current, size_t activeSlot,
                                             const std::array<uint64_t, 2>& verified);

}  // namespace pocket
