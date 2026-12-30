#pragma once

#include <algorithm>
#include <array>
#include <cstdint>
#include <optional>
#include <string_view>

#include <pocket32/network_editor.hpp>
#include <pocket32/rtc.hpp>

namespace pocket {

struct NetworkSettings {
  char ssid[33]{};
  char password[65]{};
  char host[16]{};
  char ca[4096]{};
  uint16_t port = 0;
  std::array<uint8_t, 4> ip{};
  std::array<uint8_t, 32> pin{};
};

struct VaultCredentials {
  NetworkSettings network;
  std::array<char, 65> token{};
  int64_t savedUtc = 0;
};

using VaultSalt = std::array<uint8_t, 16>;
using VaultNonce = std::array<uint8_t, 12>;
using VaultKey = std::array<uint8_t, 32>;
inline constexpr size_t vaultPrefixSize = 5;
inline constexpr size_t vaultHeaderSize = vaultPrefixSize + 8 + VaultSalt{}.size() + VaultNonce{}.size();
inline constexpr size_t vaultTagSize = 16;
inline constexpr uint64_t vaultFirstSequence = 1;
inline constexpr size_t vaultPassphraseMin = 16;
inline constexpr size_t vaultPassphraseMax = 128;
inline constexpr unsigned vaultKdfRounds = 600000;
using VaultPayload = std::array<uint8_t, 33 + 65 + 16 + 4096 + 2 + 32 + 65 + 8>;
using VaultRecord = std::array<uint8_t, vaultHeaderSize + vaultTagSize + VaultPayload{}.size()>;

struct VaultHeader {
  uint64_t sequence = 0;
  VaultSalt salt{};
  VaultNonce nonce{};
};

inline bool validVaultPassphrase(std::string_view passphrase) {
  return passphrase.size() >= vaultPassphraseMin && passphrase.size() <= vaultPassphraseMax &&
         passphrase.find('\0') == passphrase.npos;
}

inline bool vaultClockUsable(const VaultCredentials& credentials, int64_t rtc) {
  return validRtcEpoch(credentials.savedUtc) && validRtcEpoch(rtc) && rtc >= credentials.savedUtc;
}

namespace vault_detail {
inline constexpr std::array<uint8_t, vaultPrefixSize> prefix{'P', '3', '2', 'V', 1};

inline void writeInteger(uint8_t* bytes, uint64_t value, size_t count) {
  for (size_t i = 0; i < count; ++i) bytes[i] = uint8_t(value >> (i * 8));
}

inline uint64_t readInteger(const uint8_t* bytes, size_t count) {
  uint64_t value = 0;
  for (size_t i = 0; i < count; ++i) value |= uint64_t(bytes[i]) << (i * 8);
  return value;
}

inline std::optional<std::string_view> text(const char* bytes, size_t capacity) {
  const auto end = bytes + capacity;
  const auto zero = std::find(bytes, end, '\0');
  if (zero == end || std::any_of(zero, end, [](char c) { return c != '\0'; })) return std::nullopt;
  return std::string_view(bytes, size_t(zero - bytes));
}

inline bool validate(VaultCredentials& credentials) {
  auto& network = credentials.network;
  const auto ssid = text(network.ssid, sizeof(network.ssid));
  const auto password = text(network.password, sizeof(network.password));
  const auto host = text(network.host, sizeof(network.host));
  const auto ca = text(network.ca, sizeof(network.ca));
  const auto token = text(credentials.token.data(), credentials.token.size());
  if (!ssid || !validWifiSsid(*ssid) || !password || !validWifiPassword(*password) ||
      !host || !ca || ca->empty() || network.port == 0 || !token || token->size() != 64 ||
      !validRtcEpoch(credentials.savedUtc)) return false;
  if (!std::all_of(token->begin(), token->end(), [](char c) {
        return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f');
      })) return false;
  const auto ip = parseBridgeIpv4(*host);
  if (!ip) return false;
  network.ip = *ip;
  return true;
}
}  // namespace vault_detail

inline void writeVaultHeader(VaultRecord& record, uint64_t sequence, const VaultSalt& salt, const VaultNonce& nonce) {
  std::copy(vault_detail::prefix.begin(), vault_detail::prefix.end(), record.begin());
  auto* bytes = record.data() + vaultPrefixSize;
  vault_detail::writeInteger(bytes, sequence, 8);
  std::copy(salt.begin(), salt.end(), bytes + 8);
  std::copy(nonce.begin(), nonce.end(), bytes + 8 + salt.size());
}

inline std::optional<VaultHeader> readVaultHeader(const VaultRecord& record) {
  if (!std::equal(vault_detail::prefix.begin(), vault_detail::prefix.end(), record.begin())) return std::nullopt;
  const auto* bytes = record.data() + vaultPrefixSize;
  VaultHeader header{};
  header.sequence = vault_detail::readInteger(bytes, 8);
  if (!header.sequence) return std::nullopt;
  std::copy_n(bytes + 8, header.salt.size(), header.salt.begin());
  std::copy_n(bytes + 8 + header.salt.size(), header.nonce.size(), header.nonce.begin());
  return header;
}

inline bool encodeVaultCredentials(VaultCredentials& credentials, VaultPayload& payload) {
  if (!vault_detail::validate(credentials)) return false;
  auto* out = payload.data();
  const auto append = [&out](const auto& bytes) {
    out = std::copy(std::begin(bytes), std::end(bytes), out);
  };
  const auto& network = credentials.network;
  append(network.ssid);
  append(network.password);
  append(network.host);
  append(network.ca);
  vault_detail::writeInteger(out, network.port, 2);
  out += 2;
  append(network.pin);
  append(credentials.token);
  vault_detail::writeInteger(out, uint64_t(credentials.savedUtc), 8);
  return true;
}

inline bool decodeVaultCredentials(const VaultPayload& payload, VaultCredentials& credentials) {
  const auto* in = payload.data();
  const auto take = [&in](auto& bytes) {
    const auto count = std::size(bytes);
    std::copy_n(in, count, std::begin(bytes));
    in += count;
  };
  auto& network = credentials.network;
  take(network.ssid);
  take(network.password);
  take(network.host);
  take(network.ca);
  network.port = uint16_t(vault_detail::readInteger(in, 2));
  in += 2;
  take(network.pin);
  take(credentials.token);
  const auto saved = vault_detail::readInteger(in, 8);
  if (saved >= uint64_t(endRtcEpoch)) return false;
  credentials.savedUtc = int64_t(saved);
  return vault_detail::validate(credentials);
}

}  // namespace pocket
