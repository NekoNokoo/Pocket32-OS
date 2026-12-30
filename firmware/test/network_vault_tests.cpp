#include "network_vault_crypto.hpp"

#include <cstdlib>
#include <cstring>
#include <iostream>

#include <mbedtls/sha256.h>

using namespace pocket;

void check(bool ok, std::string_view message) {
  if (!ok) {
    std::cerr << message << '\n';
    std::exit(1);
  }
}

int main() {
  VaultHeader header{7};
  for (size_t i = 0; i < header.salt.size(); ++i) header.salt[i] = uint8_t(i);
  for (size_t i = 0; i < header.nonce.size(); ++i) header.nonce[i] = uint8_t(i);
  VaultCredentials credentials{};
  std::strcpy(credentials.network.ssid, "Pocket lab");
  std::strcpy(credentials.network.password, "lab credential");
  std::strcpy(credentials.network.host, "192.168.1.20");
  std::strcpy(credentials.network.ca, "certificate");
  credentials.network.port = 47323;
  credentials.network.pin.fill(0x9d);
  credentials.token.fill('a');
  credentials.token.back() = '\0';
  credentials.savedUtc = firstRtcEpoch + 60;

  // Cross-check against Python hashlib.pbkdf2_hmac and cryptography AESGCM.
  const VaultKey expectedKey{
      0xef, 0x17, 0x71, 0x44, 0xee, 0xc9, 0x42, 0x0c, 0xbc, 0x10, 0x93, 0xd2, 0xa8, 0xb3, 0x44, 0xa9,
      0x2b, 0xc5, 0x06, 0xd0, 0xd4, 0xec, 0x9c, 0x02, 0x8d, 0xd1, 0x9f, 0x83, 0x24, 0xd8, 0xc1, 0xe6};
  const std::array<uint8_t, 32> expectedRecordHash{
      0xc2, 0xd3, 0x8c, 0xb0, 0x4e, 0xfa, 0xc4, 0x57, 0x58, 0x5e, 0x02, 0x2b, 0xef, 0x77, 0x37, 0x83,
      0x42, 0xb3, 0xd8, 0xb2, 0xe4, 0x0a, 0xc4, 0x1e, 0x88, 0xc8, 0xc2, 0xcd, 0x94, 0x8c, 0x1d, 0xb5};
  VaultKey key{};
  check(deriveVaultKey("correct horse battery staple", header.salt, key) && key == expectedKey, "PBKDF2 vector");
  VaultRecord record{};
  check(sealVault(key, header, credentials, record), "encrypt the serialized settings");
  std::array<uint8_t, 32> actual{};
  check(mbedtls_sha256(record.data(), record.size(), actual.data(), 0) == 0 && actual == expectedRecordHash,
        "independent AES-256-GCM record vector");
  VaultCredentials restored{};
  check(openVault(key, record, restored) && restored.savedUtc == credentials.savedUtc &&
        restored.token == credentials.token && std::string_view(restored.network.password) == credentials.network.password,
        "recover the password and token only after authentication");

  auto wrongKey = key;
  wrongKey[0] ^= 1;
  check(!openVault(wrongKey, record, restored) && restored.token.front() == 0, "wrong key cannot expose credentials");
  for (const auto offset : {vaultPrefixSize, vaultHeaderSize - 1, vaultHeaderSize, record.size() - 1}) {
    auto corrupted = record;
    corrupted[offset] ^= 2;
    check(!openVault(key, corrupted, restored), "reject tampering with header, nonce, tag or encrypted settings");
  }
  auto olderHeader = header;
  --olderHeader.sequence;
  ++olderHeader.nonce[0];
  VaultRecord older{};
  check(sealVault(key, olderHeader, credentials, older), "create an authenticated backup in the other slot");
  auto verifiedSequence = [&](const VaultRecord& candidate) {
    return verifiedVaultSequence(key, header.salt, candidate, restored);
  };
  const auto initial = planVaultWrite(0, 0, {});
  check(initial && initial->slot == 0 && initial->sequence == 1, "new vault starts in the first slot");
  const auto normal = planVaultWrite(7, 1, {verifiedSequence(older), verifiedSequence(record)});
  check(normal && normal->slot == 0 && normal->sequence == 8, "replace the older of two verified records");
  check(restored.token.front() == 0 && restored.network.password[0] == 0,
        "slot verification clears the scratch credentials");
  record.back() ^= 1;
  const auto repair = planVaultWrite(7, 1, {verifiedSequence(older), verifiedSequence(record)});
  check(repair && repair->slot == 1 && repair->sequence == 8,
        "repair the corrupted slot and preserve the only authenticated backup");
  older.back() ^= 1;
  check(!planVaultWrite(7, 1, {verifiedSequence(older), verifiedSequence(record)}),
        "refuse to overwrite either existing slot when no authenticated backup can be read");
  const auto recovered = planVaultWrite(7, 1, {9, 7});
  check(recovered && recovered->slot == 1 && recovered->sequence == 10,
        "keep a newer authenticated record even after earlier read-back failed");
  check(!planVaultWrite(7, 1, {UINT64_MAX, 7}), "a maximum sequence cannot wrap into a fresh vault");
  std::cout << "network vault known vector and integrity checks passed\n";
}
