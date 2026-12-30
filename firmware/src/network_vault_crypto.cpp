#include "network_vault_crypto.hpp"

#include <mbedtls/gcm.h>
#include <mbedtls/pkcs5.h>
#include <mbedtls/platform_util.h>

#include <limits>
#include <memory>
#include <new>

namespace pocket {
namespace {
struct Plaintext {
  VaultPayload bytes;
  ~Plaintext() { mbedtls_platform_zeroize(bytes.data(), bytes.size()); }
};
}  // namespace

bool deriveVaultKey(std::string_view phrase, const VaultSalt& salt, VaultKey& key) {
  return validVaultPassphrase(phrase) &&
         mbedtls_pkcs5_pbkdf2_hmac_ext(MBEDTLS_MD_SHA256, reinterpret_cast<const uint8_t*>(phrase.data()),
                                     phrase.size(), salt.data(), salt.size(), vaultKdfRounds,
                                     key.size(), key.data()) == 0;
}

bool sealVault(const VaultKey& key, const VaultHeader& header, VaultCredentials& credentials, VaultRecord& record) {
  std::unique_ptr<Plaintext> plaintext(new (std::nothrow) Plaintext);
  if (!header.sequence || !plaintext || !encodeVaultCredentials(credentials, plaintext->bytes)) return false;
  writeVaultHeader(record, header.sequence, header.salt, header.nonce);
  auto* tag = record.data() + vaultHeaderSize;
  mbedtls_gcm_context gcm;
  mbedtls_gcm_init(&gcm);
  const bool sealed = mbedtls_gcm_setkey(&gcm, MBEDTLS_CIPHER_ID_AES, key.data(), unsigned(key.size() * 8)) == 0 &&
      mbedtls_gcm_crypt_and_tag(&gcm, MBEDTLS_GCM_ENCRYPT, plaintext->bytes.size(),
          header.nonce.data(), header.nonce.size(), record.data(), vaultHeaderSize,
          plaintext->bytes.data(), tag + vaultTagSize, vaultTagSize, tag) == 0;
  mbedtls_gcm_free(&gcm);
  return sealed;
}

bool openVault(const VaultKey& key, const VaultRecord& record, VaultCredentials& credentials) {
  const auto header = readVaultHeader(record);
  std::unique_ptr<Plaintext> plaintext(new (std::nothrow) Plaintext);
  if (!header || !plaintext) return false;
  const auto* tag = record.data() + vaultHeaderSize;
  mbedtls_gcm_context gcm;
  mbedtls_gcm_init(&gcm);
  const bool opened = mbedtls_gcm_setkey(&gcm, MBEDTLS_CIPHER_ID_AES, key.data(), unsigned(key.size() * 8)) == 0 &&
      mbedtls_gcm_auth_decrypt(&gcm, plaintext->bytes.size(),
          header->nonce.data(), header->nonce.size(), record.data(), vaultHeaderSize,
          tag, vaultTagSize, tag + vaultTagSize, plaintext->bytes.data()) == 0 &&
      decodeVaultCredentials(plaintext->bytes, credentials);
  mbedtls_gcm_free(&gcm);
  if (!opened) mbedtls_platform_zeroize(&credentials, sizeof(credentials));
  return opened;
}

uint64_t verifiedVaultSequence(const VaultKey& key, const VaultSalt& salt, const VaultRecord& record,
                               VaultCredentials& scratch) {
  const auto header = readVaultHeader(record);
  const uint64_t sequence = header && header->salt == salt && openVault(key, record, scratch) ? header->sequence : 0;
  mbedtls_platform_zeroize(&scratch, sizeof(scratch));
  return sequence;
}

std::optional<VaultWritePlan> planVaultWrite(uint64_t current, size_t activeSlot,
                                             const std::array<uint64_t, 2>& verified) {
  if (!current) return VaultWritePlan{0, vaultFirstSequence};
  const size_t otherSlot = 1 - activeSlot;
  const size_t newest = verified[otherSlot] > verified[activeSlot] ? otherSlot : activeSlot;
  const auto sequence = std::max(current, verified[newest]);
  if (!verified[newest] || sequence == std::numeric_limits<uint64_t>::max()) return std::nullopt;
  return VaultWritePlan{1 - newest, sequence + 1};
}

}  // namespace pocket
