#include "wifi_bridge.hpp"
#include "network_vault_sd.hpp"

#include <Arduino.h>
#include <WiFi.h>
#include <esp_core_dump.h>
#include <esp_heap_caps.h>
#include <esp_transport_ssl.h>
#include <esp_transport_ws.h>
#include <esp_wifi.h>
#include <mbedtls/platform_util.h>
#include <mbedtls/sha256.h>
#include <mbedtls/ssl.h>
#include <mbedtls/x509_crt.h>
#include <mdns.h>
#include <sys/time.h>
#include <yyjson.h>

#include <atomic>
#include <memory>
#include <new>

#include <pocket32/profile_cache.hpp>
#include <pocket32/offline_profiles.hpp>
#include <pocket32/bridge_setup.hpp>
#include <pocket32/network_editor.hpp>
#include <pocket32/device_discovery.hpp>
#include <pocket32/rtc.hpp>

namespace pocket {
struct PreparedHost {
  NetworkSettings network{};
  mbedtls_x509_crt trust{};

  PreparedHost() { mbedtls_x509_crt_init(&trust); }
  ~PreparedHost() {
    mbedtls_x509_crt_free(&trust);
    mbedtls_platform_zeroize(&network, sizeof(network));
  }
};

namespace {
using Text = std::string_view;
using Value = yyjson_val*;
constexpr int networkTimeout = 1800;
constexpr uint32_t discoveryInterval = 30000;

std::unique_ptr<PreparedHost> activeIdentity;
std::unique_ptr<PreparedHost> pendingHost;
struct PendingSettings {
  char ssid[33]{};
  char password[65]{};
  char host[16]{};
  std::array<uint8_t, 4> ip{};
  uint16_t port = 0;
  bool wifi = false;
  bool endpoint = false;
};
PendingSettings pending;
std::array<uint8_t, 4> tlsPeerIp;
std::atomic<bool> renew{false};

NetworkSettings& settings() { return activeIdentity->network; }

Text field(Value value, const char* key) {
  const auto entry = yyjson_obj_get(value, key);
  const auto* bytes = yyjson_get_str(entry);
  return bytes ? Text(bytes, yyjson_get_len(entry)) : Text{};
}

template <size_t size>
bool copyText(char (&output)[size], Text text, bool emptyAllowed = false) {
  if ((!emptyAllowed && text.empty()) || text.size() >= size || text.find('\0') != Text::npos) return false;
  std::copy(text.begin(), text.end(), output);
  return true;
}

int nibble(char byte) {
  if (byte >= '0' && byte <= '9') return byte - '0';
  if (byte >= 'a' && byte <= 'f') return byte - 'a' + 10;
  return -1;
}

bool parsePin(Text pin, std::array<uint8_t, 32>& output) {
  if (pin.size() != output.size() * 2) return false;
  for (size_t i = 0; i < output.size(); ++i) {
    const auto first = nibble(pin[i * 2]), second = nibble(pin[i * 2 + 1]);
    if (first < 0 || second < 0) return false;
    output[i] = uint8_t((first << 4) | second);
  }
  return true;
}

int compareTime(const mbedtls_x509_time& cert, const std::tm& now) {
  const std::array<int, 6> value{cert.year, cert.mon, cert.day, cert.hour, cert.min, cert.sec};
  const std::array<int, 6> current{now.tm_year + 1900, now.tm_mon + 1, now.tm_mday, now.tm_hour, now.tm_min, now.tm_sec};
  if (value < current) return -1;
  return value == current ? 0 : 1;
}

int verifyServer(void*, mbedtls_x509_crt* certificate, int depth, uint32_t* flags) {
  std::tm utc{};
  const auto epoch = std::time(nullptr);
  if (!gmtime_r(&epoch, &utc) || compareTime(certificate->valid_from, utc) > 0 ||
      compareTime(certificate->valid_to, utc) < 0) {
    *flags |= MBEDTLS_X509_BADCERT_OTHER;
  }
  if (depth != 0) return 0;

  std::array<uint8_t, 32> digest{};
  if (mbedtls_sha256(certificate->raw.p, certificate->raw.len, digest.data(), 0) != 0) {
    *flags |= MBEDTLS_X509_BADCERT_OTHER;
    return 0;
  }
  uint8_t different = 0;
  for (size_t i = 0; i < digest.size(); ++i) different |= digest[i] ^ settings().pin[i];
  if (different) *flags |= MBEDTLS_X509_BADCERT_OTHER;

  for (const auto* entry = &certificate->subject_alt_names; entry; entry = entry->next) {
    const auto& name = entry->buf;
    if (name.tag == 0x87 && name.len == tlsPeerIp.size() &&
        std::equal(tlsPeerIp.begin(), tlsPeerIp.end(), name.p)) {
      *flags &= ~MBEDTLS_X509_BADCERT_CN_MISMATCH;
      return 0;
    }
  }
  *flags |= MBEDTLS_X509_BADCERT_CN_MISMATCH;
  return 0;
}

esp_err_t attachTrust(void* context) {
  if (!activeIdentity) return ESP_ERR_INVALID_STATE;
  auto* config = static_cast<mbedtls_ssl_config*>(context);
  mbedtls_ssl_conf_authmode(config, MBEDTLS_SSL_VERIFY_REQUIRED);
  mbedtls_ssl_conf_ca_chain(config, &activeIdentity->trust, nullptr);
  mbedtls_ssl_conf_verify(config, verifyServer, nullptr);
  return ESP_OK;
}

struct Socket {
  esp_transport_handle_t tls = esp_transport_ssl_init();
  esp_transport_handle_t ws = tls ? esp_transport_ws_init(tls) : nullptr;

  ~Socket() {
    if (ws) {
      esp_transport_close(ws);
      esp_transport_destroy(ws);
    }
    if (tls) esp_transport_destroy(tls);
  }

  bool connect(const BridgeCandidate& peer) const {
    if (!ws) return false;
    tlsPeerIp = peer.ip;
    char host[16]{};
    std::snprintf(host, sizeof(host), "%u.%u.%u.%u", unsigned(peer.ip[0]), unsigned(peer.ip[1]),
                  unsigned(peer.ip[2]), unsigned(peer.ip[3]));
    esp_transport_ssl_set_tls_version(tls, ESP_TLS_VER_TLS_1_2);
    esp_transport_ssl_crt_bundle_attach(tls, attachTrust);
    esp_transport_ws_config_t config{};
    config.ws_path = "/ws";
    config.user_agent = "Pocket32 X4 Pro";
    // The library handles WebSocket control frames. Pocket heartbeat is independent.
    if (esp_transport_ws_set_config(ws, &config) != ESP_OK) return false;
    return esp_transport_connect(ws, host, peer.port, networkTimeout) == 0 &&
           esp_transport_ws_get_upgrade_request_status(ws) == 101;
  }

  bool send(const DevicePacket& packet) const {
    const auto op = static_cast<ws_transport_opcodes_t>(WS_TRANSPORT_OPCODES_FIN | WS_TRANSPORT_OPCODES_TEXT);
    return esp_transport_ws_send_raw(ws, op, packet.text.data(), int(packet.length), networkTimeout) == int(packet.length);
  }
};

std::array<uint8_t, 4> octets(IPAddress ip) { return {ip[0], ip[1], ip[2], ip[3]}; }

bool onWifiSubnet(const BridgeCandidate& candidate) {
  return localBridgeCandidate(candidate, octets(WiFi.localIP()), octets(WiFi.subnetMask()));
}

std::array<BridgeCandidate, 3> discoverBridges(BridgeCandidate preferred) {
  std::array<BridgeCandidate, 3> candidates{};
  if (mdns_init() != ESP_OK) return candidates;
  mdns_result_t* response = nullptr;
  if (mdns_query_ptr("_pocket32", "_tcp", 1200, 8, &response) == ESP_OK) {
    size_t count = 0;
    for (auto* item = response; item && count < candidates.size(); item = item->next) {
      if (!item->instance_name || !matchesBridgeInstance(item->instance_name, settings().pin, item->port)) continue;
      for (auto* addr = item->addr; addr && count < candidates.size(); addr = addr->next) {
        if (addr->addr.type != ESP_IPADDR_TYPE_V4) continue;
        const BridgeCandidate candidate{octets(IPAddress(addr->addr.u_addr.ip4.addr)), item->port};
        const auto end = candidates.begin() + count;
        if (!(candidate == preferred) && onWifiSubnet(candidate) && std::find(candidates.begin(), end, candidate) == end) {
          candidates[count++] = candidate;
        }
      }
    }
  }
  if (response) mdns_query_results_free(response);
  mdns_free();
  return candidates;
}

class Incoming {
 public:
  explicit Incoming(char* buffer) : buffer_(buffer) {}

  bool read(esp_transport_handle_t ws) {
    complete_ = false;
    if ((remaining_ || fragmented_) && millis() - startedAt_ > 10000) return false;
    const auto count = esp_transport_read(ws, chunk_.data(), int(chunk_.size()), remaining_ ? networkTimeout : 80);
    if (count < 0 || (count == 0 && remaining_ != 0)) return false;
    const auto op = esp_transport_ws_get_read_opcode(ws);
    if (op == WS_TRANSPORT_OPCODES_CLOSE) return false;
    if (op == WS_TRANSPORT_OPCODES_NONE || op == WS_TRANSPORT_OPCODES_PING || op == WS_TRANSPORT_OPCODES_PONG) return count == 0;
    if (!remaining_) {
      const auto announced = esp_transport_ws_get_read_payload_len(ws);
      if (announced < 0 || size_t(announced) > maxWireBytes - length_) return false;
      if (op != (fragmented_ ? WS_TRANSPORT_OPCODES_CONT : WS_TRANSPORT_OPCODES_TEXT)) return false;
      remaining_ = size_t(announced);
      if (length_ == 0 && !fragmented_) startedAt_ = millis();
      fragmented_ = !esp_transport_ws_get_fin_flag(ws);
    }
    if (size_t(count) > remaining_) return false;
    std::copy_n(chunk_.data(), count, buffer_ + length_);
    length_ += size_t(count);
    remaining_ -= size_t(count);
    complete_ = remaining_ == 0 && !fragmented_;
    return complete_ || millis() - startedAt_ <= 10000;
  }

  std::optional<Text> message() {
    if (!complete_) return std::nullopt;
    const Text message(buffer_, length_);
    complete_ = false;
    length_ = 0;
    return message;
  }

 private:
  char* buffer_;
  std::array<char, 2048> chunk_{};
  size_t length_ = 0;
  size_t remaining_ = 0;
  uint32_t startedAt_ = 0;
  bool fragmented_ = false;
  bool complete_ = false;
};

void clearBytes(void* memory, size_t size) {
  auto* bytes = static_cast<volatile char*>(memory);
  while (size--) *bytes++ = 0;
}

}  // namespace

bool WifiBridge::configure(Text json, bool (*syncClock)(int64_t)) {
  std::unique_ptr<yyjson_doc, decltype(&yyjson_doc_free)> doc(yyjson_read(json.data(), json.size(), 0), &yyjson_doc_free);
  const auto value = yyjson_doc_get_root(doc.get());
  if (const auto clock = yyjson_obj_get(value, "rtc_epoch"); clock) {
    const uint64_t epoch = yyjson_get_uint(clock);
    return yyjson_obj_size(value) == 1 && yyjson_is_int(clock) && epoch >= uint64_t(firstRtcEpoch) &&
           epoch < uint64_t(endRtcEpoch) && syncClock(int64_t(epoch));
  }
  if (vault_ && vault_->jobState() != VaultJobState::idle) return false;
  const auto code = field(value, "code");
  if (configured_) {
    if (yyjson_obj_size(value) != 1) return false;
    const std::lock_guard lock(mutex_);
    return renewPairingCode(code);
  }

  const auto port = yyjson_obj_get(value, "port");
  const auto epoch = yyjson_obj_get(value, "epoch");
  const uint64_t time = yyjson_get_uint(epoch);
  const auto pass = yyjson_obj_get(value, "password");
  std::unique_ptr<PreparedHost> next(new (std::nothrow) PreparedHost);
  if (!next) return false;
  auto& requested = next->network;
  IPAddress address;
  if (yyjson_obj_size(value) != 8 || !yyjson_is_int(port) || yyjson_get_uint(port) == 0 ||
      yyjson_get_uint(port) > 65535 || !yyjson_is_int(epoch) || time < 1577836800 || time > 4102444800ULL ||
      !copyText(requested.ssid, field(value, "ssid")) ||
      !yyjson_is_str(pass) || !copyText(requested.password, field(value, "password"), true) ||
      !copyText(requested.host, field(value, "host")) || !address.fromString(requested.host) ||
      !copyText(requested.ca, field(value, "ca")) || !parsePin(field(value, "pin"), requested.pin)) return false;
  for (size_t i = 0; i < requested.ip.size(); ++i) requested.ip[i] = address[i];
  requested.port = uint16_t(yyjson_get_uint(port));
  const std::lock_guard lock(mutex_);
  return start(std::move(next), code, false, int64_t(time));
}

bool WifiBridge::start(std::unique_ptr<PreparedHost> next, Text credential, bool token, int64_t epoch,
                      bool (*syncClock)(int64_t)) {
  if (!next || credential.size() != (token ? 64 : 12) ||
      !std::all_of(credential.begin(), credential.end(), [](char byte) { return nibble(byte) >= 0; })) return false;
  const auto* ca = next->network.ca;
  if (mbedtls_x509_crt_parse(&next->trust, reinterpret_cast<const uint8_t*>(ca), strlen(ca) + 1) != 0) return false;
  const timeval clock{static_cast<time_t>(epoch), 0};
  const bool clockReady = syncClock ? syncClock(epoch) : settimeofday(&clock, nullptr) == 0;
  if (!clockReady) return false;
  session_.resetHost();
  if (token) session_.restoreToken(credential);
  else session_.pairingCode(credential);
  if (workerStarted_) {
    pendingHost = std::move(next);
    hostChange_ = true;
    clearBytes(&pending, sizeof(pending));
    networkChange_.store(true);
  } else {
    frameBuffer_ = static_cast<char*>(heap_caps_malloc(maxWireBytes, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
    if (!frameBuffer_) {
      session_.resetHost();
      return false;
    }
    activeIdentity = std::move(next);
    if (xTaskCreate(runTask, "pocket-wss", 12288, this, 1, nullptr) != pdPASS) {
      heap_caps_free(frameBuffer_);
      frameBuffer_ = nullptr;
      activeIdentity.reset();
      session_.resetHost();
      return false;
    }
    workerStarted_ = true;
  }
  configured_.store(true);
  vaultNeedsSave_ = false;
  return true;
}

void WifiBridge::disconnectHost() {
  session_.resetHost();
  configured_.store(false);
  vaultNeedsSave_ = false;
  if (workerStarted_) {
    pendingHost.reset();
    hostChange_ = true;
    clearBytes(&pending, sizeof(pending));
    networkChange_.store(true);
  }
}

bool WifiBridge::restoreVault(const VaultCredentials& credentials, int64_t rtc) {
  if (!vaultClockUsable(credentials, rtc)) return false;
  std::unique_ptr<PreparedHost> next(new (std::nothrow) PreparedHost);
  if (!next) return false;
  next->network = credentials.network;
  return start(std::move(next), credentials.token.data(), true, rtc);
}

bool WifiBridge::canStartCardSetup() const {
  return vault_ && canImportBridgeSetup(vault_->available(), vault_->exists(),
                                      vault_->jobState() != VaultJobState::idle, session_.deviceToken());
}

bool WifiBridge::startCardSetup(const NetworkSettings& requested, Text code, int64_t utc, bool (*syncClock)(int64_t)) {
  if (!canStartCardSetup() || !validRtcEpoch(utc) ||
      !validWifiSsid(requested.ssid) || !validWifiPassword(requested.password)) return false;
  std::unique_ptr<PreparedHost> next(new (std::nothrow) PreparedHost);
  if (!next) return false;
  next->network = requested;
  return start(std::move(next), code, false, utc, syncClock);
}

bool WifiBridge::canSaveVault() const {
  return configured_ && vault_ && !suspended_.load() && !networkChange_.load() &&
         session_.link() == DeviceLink::online && WiFi.status() == WL_CONNECTED;
}

bool WifiBridge::saveVault() {
  if (!canSaveVault() || !vault_->save(settings(), session_.deviceToken(), std::time(nullptr))) return false;
  vaultNeedsSave_ = false;
  return true;
}

bool WifiBridge::renewPairingCode(Text code) {
  if (!configured_ || !session_.pairingCode(code)) return false;
  vaultNeedsSave_ = true;
  renew.store(true);
  return true;
}

ConnectionView WifiBridge::connectionView() const {
  if (hostChange_) {
    if (!pendingHost) return {};
    const auto& next = pendingHost->network;
    return {next.ssid, next.host, next.port};
  }
  if (!activeIdentity) return {};
  return {pending.wifi ? pending.ssid : settings().ssid, pending.endpoint ? pending.host : settings().host,
          pending.endpoint ? pending.port : settings().port};
}

bool WifiBridge::updateWifi(Text ssid, Text password) {
  if (!configured_ || hostChange_ || !validWifiSsid(ssid) || !validWifiPassword(password)) return false;
  if (!pending.wifi && ssid == settings().ssid && password == settings().password) return true;
  clearBytes(pending.ssid, sizeof(pending.ssid));
  clearBytes(pending.password, sizeof(pending.password));
  copyText(pending.ssid, ssid);
  copyText(pending.password, password, true);
  pending.wifi = true;
  vaultNeedsSave_ = true;
  session_.disconnected();
  networkChange_.store(true);
  return true;
}

bool WifiBridge::updateAddress(Text host, uint16_t port) {
  const auto ip = parseBridgeIpv4(host);
  if (!configured_ || hostChange_ || !port || !ip) return false;
  if (!pending.endpoint && host == settings().host && port == settings().port) return true;
  clearBytes(pending.host, sizeof(pending.host));
  copyText(pending.host, host);
  pending.ip = *ip;
  pending.port = port;
  pending.endpoint = true;
  vaultNeedsSave_ = true;
  session_.disconnected();
  networkChange_.store(true);
  return true;
}

void WifiBridge::applyNetworkChange() {
  const std::lock_guard lock(mutex_);
  if (hostChange_) {
    activeIdentity = std::move(pendingHost);
    hostChange_ = false;
  }
  if (pending.wifi) {
    std::copy(std::begin(pending.ssid), std::end(pending.ssid), settings().ssid);
    clearBytes(settings().password, sizeof(settings().password));
    std::copy(std::begin(pending.password), std::end(pending.password), settings().password);
  }
  if (pending.endpoint) {
    std::copy(std::begin(pending.host), std::end(pending.host), settings().host);
    settings().ip = pending.ip;
    settings().port = pending.port;
  }
  clearBytes(&pending, sizeof(pending));
  networkChange_.store(false);
}

void WifiBridge::pollConsole(bool (*syncClock)(int64_t)) {
  for (int i = 0; i < 512 && Serial.available(); ++i) {
    const auto byte = Serial.read();
    if (byte == '\n') {
      if (length_ || discard_) {
        if (!discard_ && length_ && line_[length_ - 1] == '\r') --length_;
        const bool accepted = !discard_ && configure(Text(line_.data(), length_), syncClock);
        clearBytes(line_.data(), line_.size());
        Serial.println(accepted ? "Pocket32 LAN settings accepted" : "Pocket32 LAN settings rejected");
      }
      length_ = 0;
      discard_ = false;
    } else if (length_ < line_.size() && !discard_) {
      line_[length_++] = char(byte);
    } else {
      discard_ = true;
    }
  }
}

void WifiBridge::setSuspended(bool suspended) {
  // The caller holds the model mutex. Any in-flight action is abandoned locally.
  suspended_.store(suspended);
  if (suspended) {
    renew.store(true);
    session_.disconnected();
  }
}

void WifiBridge::runTask(void* self) {
  static_cast<WifiBridge*>(self)->network();
  vTaskDelete(nullptr);
}

void WifiBridge::network() {
  WiFi.persistent(false);
  bool wifiStarted = false;
  uint32_t nextWifi = 0;
  uint32_t lastDiscovery = millis() - discoveryInterval;
  BridgeCandidate found;
  for (;;) {
    if (suspended_.load()) {
      wifiStarted = false;
      wifiConnected_.store(false);
      if (!radioOff_.load() && WiFi.mode(WIFI_OFF)) radioOff_.store(true);
      delay(100);
      continue;
    }
    if (networkChange_.load()) {
      wifiConnected_.store(false);
      if (!radioOff_.load() && !WiFi.mode(WIFI_OFF)) {
        delay(200);
        continue;
      }
      wifiStarted = false;
      radioOff_.store(true);
      applyNetworkChange();
    }
    if (!configured_.load() || networkChange_.load()) {
      delay(50);
      continue;
    }
    if (!wifiStarted) {
      {
        const std::lock_guard lock(mutex_);
        if (suspended_.load() || !configured_.load() || networkChange_.load()) continue;
        radioOff_.store(false);
      }
      if (!WiFi.mode(WIFI_STA) || esp_wifi_set_storage(WIFI_STORAGE_RAM) != ESP_OK) {
        Serial.println("Pocket32 Wi-Fi RAM configuration failed");
        delay(2000);
        continue;
      }
      WiFi.setAutoReconnect(true);
      WiFi.begin(settings().ssid, settings().password);
      wifiStarted = true;
      nextWifi = millis();
      lastDiscovery = nextWifi - discoveryInterval;
      found = {};
    }
    bool canConnect;
    {
      const std::lock_guard lock(mutex_);
      if (suspended_.load() || networkChange_.load()) continue;
      canConnect = session_.canConnect();
    }
    const bool wifiConnected = WiFi.status() == WL_CONNECTED;
    wifiConnected_.store(wifiConnected);
    if (!canConnect || !wifiConnected) {
      if (canConnect && millis() - nextWifi >= 12000) {
        nextWifi = millis();
        WiFi.reconnect();
      }
      delay(200);
      continue;
    }
    renew.store(false);
    {
      const BridgeCandidate preferred{settings().ip, settings().port};
      std::optional<Socket> socket;
      const auto tryBridge = [&](const BridgeCandidate& peer) {
        if (renew.load() || suspended_.load() || networkChange_.load() || WiFi.status() != WL_CONNECTED) return false;
        if (socket.emplace().connect(peer)) return true;
        socket.reset();
        return false;
      };
      if (!tryBridge(preferred)) {
        if (found.port && (!onWifiSubnet(found) || !tryBridge(found))) found = {};
        if (!socket && !renew.load() && !suspended_.load() && !networkChange_.load() &&
            WiFi.status() == WL_CONNECTED && millis() - lastDiscovery >= discoveryInterval) {
          lastDiscovery = millis();
          for (const auto candidate : discoverBridges(preferred)) {
            if (candidate.port && tryBridge(candidate)) {
              found = candidate;
              break;
            }
          }
        }
      }
      bool connected = false;
      if (socket) {
        const std::lock_guard lock(mutex_);
        if (!suspended_.load() && !renew.load() && !networkChange_.load()) {
          session_.connected(millis());
          connected = true;
        }
      }
      if (connected) {
        Incoming frames(frameBuffer_);
        PublishedProfileSave publishedProfile;
        while (!renew.load() && !networkChange_.load() && WiFi.status() == WL_CONNECTED && frames.read(socket->ws)) {
          DevicePacket packet;
          {
            const std::lock_guard lock(mutex_);
            if (renew.load() || networkChange_.load()) break;
            const auto previousProfile = session_.profileChanges();
            const auto previousLink = session_.link();
            if (const auto message = frames.message(); message && !session_.receive(*message, millis())) break;
            if (session_.timedOut(millis())) break;
            if (vault_ && vault_->active() && vaultNeedsSave_ &&
                previousLink != DeviceLink::online && session_.link() == DeviceLink::online && !saveVault()) {
              Serial.println("Pocket32 encrypted network settings save failed");
            }
            if (cache_ && session_.link() == DeviceLink::online) {
              // Offline selection and both SD caches share this model lock and their scratch buffer.
              const auto failed = publishedProfile.poll(session_.profile(), *cache_, *offlineProfiles_,
                                                        session_.profileChanges() != previousProfile, millis());
              if (failed.active) Serial.println("Pocket32 microSD active profile save failed");
              if (failed.archive) Serial.println("Pocket32 microSD archive save failed");
            }
            packet = session_.next(millis(), std::time(nullptr));
          }
          if (packet.length) {
            const bool sent = !renew.load() && !networkChange_.load() && socket->send(packet);
            clearBytes(packet.text.data(), packet.text.size());
            if (!sent) break;
          }
        }
        const std::lock_guard lock(mutex_);
        session_.disconnected();
      }
    }
    wifiConnected_.store(WiFi.status() == WL_CONNECTED);
    for (int step = 0; step < 20 && !suspended_.load() && !networkChange_.load(); ++step) delay(100);
  }
}
}  // namespace pocket

// The prebuilt ESP-IDF panic path otherwise writes task stacks with credentials to flash.
extern "C" void __wrap_esp_core_dump_write(panic_info_t*) {}
