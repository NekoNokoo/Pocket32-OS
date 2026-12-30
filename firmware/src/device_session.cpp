#include <pocket32/sleep_image.hpp>
#include <pocket32/device_session.hpp>

#include <pocket32/base64.hpp>
#include <cmath>
#include <cstring>
#include <cstdio>
#include <memory>
#include <limits>
#include <yyjson.h>

namespace pocket {
namespace {
using Text = std::string_view;
using Value = yyjson_val*;

Text asText(Value value) {
  const auto* raw = yyjson_get_str(value);
  return raw ? Text(raw, yyjson_get_len(value)) : Text{};
}

Text field(Value value, const char* key) { return asText(yyjson_obj_get(value, key)); }

bool hex(Text value, size_t size) {
  return value.size() == size && std::all_of(value.begin(), value.end(), [](unsigned char ch) {
    return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f');
  });
}

bool idValid(Text id) {
  if (id.empty() || id.size() > 64) return false;
  const auto alnum = [](char ch) {
    return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z');
  };
  return alnum(id.front()) && std::all_of(id.begin() + 1, id.end(), [&](char ch) {
    return alnum(ch) || ch == '.' || ch == '_' || ch == '-';
  });
}

bool envelope(Value value) {
  if (!yyjson_is_obj(value) || yyjson_obj_size(value) < 4 || yyjson_obj_size(value) > 5) return false;
  size_t index, count;
  Value key, entry;
  yyjson_obj_foreach(value, index, count, key, entry) {
    const auto name = asText(key);
    if ((name != "v" && name != "type" && name != "timestamp" && name != "requestId" && name != "payload") ||
        yyjson_obj_getn(value, name.data(), name.size()) != entry) return false;
  }
  const auto timestamp = field(value, "timestamp");
  const auto request = yyjson_obj_get(value, "requestId");
  return yyjson_is_int(yyjson_obj_get(value, "v")) && yyjson_get_uint(yyjson_obj_get(value, "v")) == 1 &&
         idValid(field(value, "type")) && timestamp.size() >= 20 && timestamp.size() <= 35 && timestamp[10] == 'T' &&
         (!request || idValid(asText(request))) && yyjson_is_obj(yyjson_obj_get(value, "payload"));
}

bool telemetryTime(Text timestamp, std::array<char, 12>& text) {
  if (timestamp.size() < 20 || timestamp.size() > 30 || timestamp.back() != 'Z' ||
      timestamp[4] != '-' || timestamp[7] != '-' || timestamp[10] != 'T' ||
      timestamp[13] != ':' || timestamp[16] != ':') return false;
  const auto digits = [](Text part) {
    return std::all_of(part.begin(), part.end(), [](char byte) { return byte >= '0' && byte <= '9'; });
  };
  for (const auto index : {0, 2, 5, 8, 11, 14, 17}) {
    if (!digits(timestamp.substr(index, 2))) return false;
  }
  if (timestamp.size() != 20 &&
      (timestamp.size() < 22 || timestamp[19] != '.' || !digits(timestamp.substr(20, timestamp.size() - 21)))) return false;
  const auto numberAt = [timestamp](size_t at) { return 10 * (timestamp[at] - '0') + timestamp[at + 1] - '0'; };
  const int year = 100 * numberAt(0) + numberAt(2);
  const int month = numberAt(5);
  const int day = numberAt(8);
  constexpr int days[]{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31};
  const bool leap = year % 4 == 0 && (year % 100 != 0 || year % 400 == 0);
  if (month < 1 || month > 12 || day < 1 || day > days[month - 1] + (month == 2 && leap) ||
      numberAt(11) > 23 || numberAt(14) > 59 || numberAt(17) > 59) return false;
  text = {timestamp[8], timestamp[9], '.', timestamp[5], timestamp[6], ' ',
          timestamp[11], timestamp[12], ':', timestamp[14], timestamp[15], '\0'};
  return true;
}

constexpr size_t maxLaunchers = 96;

bool hasKeys(Value value, std::initializer_list<const char*> keys) {
  return yyjson_is_obj(value) && yyjson_obj_size(value) == keys.size() &&
         std::all_of(keys.begin(), keys.end(), [value](auto* key) { return yyjson_obj_get(value, key) != nullptr; });
}

bool wireLabel(Text label, size_t maxBytes) {
  return !label.empty() && label.size() <= maxBytes &&
         std::none_of(label.begin(), label.end(), [](unsigned char c) { return c < 0x20 || c == 0x7f; });
}

Value catalogProfiles(yyjson_doc* document) {
  return yyjson_obj_get(yyjson_obj_get(yyjson_doc_get_root(document), "payload"), "profiles");
}

bool validCatalogProfiles(Value profiles, Text active) {
  constexpr size_t limit = 16;
  const auto count = yyjson_arr_size(profiles);
  if (!yyjson_is_arr(profiles) || count == 0 || count > limit || !idValid(active)) return false;
  std::array<Text, limit> seen{};
  size_t i, n;
  Value item;
  bool includesActive = false;
  yyjson_arr_foreach(profiles, i, n, item) {
    const auto id = field(item, "id");
    if (!hasKeys(item, {"id", "title"}) || !idValid(id) || !wireLabel(field(item, "title"), 240) ||
        std::find(seen.begin(), seen.begin() + i, id) != seen.begin() + i) return false;
    includesActive = includesActive || id == active;
    seen[i] = id;
  }
  return includesActive;
}

std::optional<LauncherSection> launcherSection(Text kind) {
  if (kind == "media") return LauncherSection::media;
  if (kind == "application" || kind == "shortcut" || kind == "diagnostic") return LauncherSection::applications;
  return std::nullopt;
}

Value launchersIn(yyjson_doc* doc) {
  return yyjson_obj_get(yyjson_obj_get(yyjson_doc_get_root(doc), "payload"), "items");
}

bool validLaunchers(Value items) {
  if (!yyjson_is_arr(items) || yyjson_arr_size(items) > maxLaunchers) return false;
  std::array<Text, maxLaunchers> seen{};
  size_t i, count;
  Value item;
  yyjson_arr_foreach(items, i, count, item) {
    const auto id = field(item, "id");
    const auto label = field(item, "label");
    if (!hasKeys(item, {"id", "label", "kind"}) || !idValid(id) || !wireLabel(label, 320) ||
        !launcherSection(field(item, "kind")) || std::find(seen.begin(), seen.begin() + i, id) != seen.begin() + i) return false;
    seen[i] = id;
  }
  return true;
}

DevicePacket makePacket(const char* kind, const char* id, const char* payload, std::time_t utc) {
  DevicePacket packet;
  std::tm time{};
#ifdef _WIN32
  if (gmtime_s(&time, &utc) != 0) return packet;
#else
  if (!gmtime_r(&utc, &time)) return packet;
#endif
  char stamp[26]{};
  if (!std::strftime(stamp, sizeof(stamp), "%Y-%m-%dT%H:%M:%SZ", &time)) return packet;
  const int size = std::snprintf(packet.text.data(), packet.text.size(),
      "{\"v\":1,\"type\":\"%s\",\"requestId\":\"%s\",\"timestamp\":\"%s\",\"payload\":%s}",
      kind, id, stamp, payload);
  if (size > 0 && size < int(packet.text.size())) packet.length = size;
  return packet;
}
}  // namespace

DeviceSession::~DeviceSession() {
  yyjson_doc_free(launcherDocument_);
  yyjson_doc_free(profileCatalogDocument_);
}

void DeviceSession::clearLaunchers() {
  if (!launcherDocument_) return;
  yyjson_doc_free(launcherDocument_);
  launcherDocument_ = nullptr;
  ++launcherChanges_;
}

size_t DeviceSession::launcherCount(LauncherSection section) const {
  size_t index, count, matching = 0;
  Value entry;
  yyjson_arr_foreach(launchersIn(launcherDocument_), index, count, entry) {
    if (launcherSection(field(entry, "kind")) == section) ++matching;
  }
  return matching;
}

std::optional<LauncherView> DeviceSession::launcher(LauncherSection section, size_t index) const {
  size_t i, count;
  Value entry;
  yyjson_arr_foreach(launchersIn(launcherDocument_), i, count, entry) {
    if (launcherSection(field(entry, "kind")) == section && index-- == 0)
      return LauncherView{field(entry, "id"), field(entry, "label")};
  }
  return std::nullopt;
}

void DeviceSession::clearProfileCatalog() {
  if (!profileCatalogDocument_) return;
  yyjson_doc_free(profileCatalogDocument_);
  profileCatalogDocument_ = nullptr;
  ++profileCatalogChanges_;
}

size_t DeviceSession::availableProfileCount() const { return yyjson_arr_size(catalogProfiles(profileCatalogDocument_)); }

std::optional<AvailableProfile> DeviceSession::availableProfile(size_t index) const {
  if (const auto row = yyjson_arr_get(catalogProfiles(profileCatalogDocument_), index))
    return AvailableProfile{field(row, "id"), field(row, "title")};
  return std::nullopt;
}

bool DeviceSession::activatingProfile() const {
  return profileActivation_ == ProfileActivationState::pending || profileActivation_ == ProfileActivationState::applying;
}

void DeviceSession::finishProfileActivation(ProfileActivationState state) {
  profileRequest_.fill(0);
  selectedProfile_.fill(0);
  profileExpectedRevision_ = 0;
  profileActivation_ = state;
}

bool DeviceSession::beginProfileActivation(Text id) {
  if (link_ != DeviceLink::online || activatingProfile() || action_.front() || networkUpdate_.active() ||
      !idValid(id) || id == profile_.id()) return false;
  for (size_t index = 0; index < availableProfileCount(); ++index) {
    if (availableProfile(index)->id != id) continue;
    std::copy(id.begin(), id.end(), selectedProfile_.begin());
    profileActivation_ = ProfileActivationState::pending;
    return true;
  }
  return false;
}

bool DeviceSession::pairingCode(Text code) {
  if (!hex(code, 12)) return false;
  disconnected();
  token_.fill(0);
  std::copy(code.begin(), code.end(), code_.begin());
  link_ = DeviceLink::offline;
  return true;
}

bool DeviceSession::restoreToken(Text token) {
  if (!hex(token, 64)) return false;
  disconnected();
  code_.fill(0);
  std::copy(token.begin(), token.end(), token_.begin());
  link_ = DeviceLink::offline;
  return true;
}

bool DeviceSession::canConnect() const { return code_.front() || token_.front(); }

void DeviceSession::resetHost() {
  code_.fill(0);
  token_.fill(0);
  disconnected();
  readings_ = {};
  media_ = {};
  historyAt_=0;
  actionState_ = ActionState::idle;
  profileActivation_ = ProfileActivationState::idle;
  revision_ = 0;
  ++changes_;
}

void DeviceSession::connected(uint32_t now) {
  disconnected();
  if (!canConnect()) return;
  link_ = DeviceLink::waitingHello;
  phaseAt_ = now;
  revision_ = 0;
}

void DeviceSession::disconnected() {
  clearLaunchers();
  clearProfileCatalog();
  if (activatingProfile()) finishProfileActivation(ProfileActivationState::interrupted);
  if (networkUpdate_.active()) networkUpdate_.fail(NetworkUpdateState::interrupted);
  updateRequest_.fill(0);
  updateSent_ = false;
  if (link_ == DeviceLink::online) ++changes_;
  link_ = canConnect() ? DeviceLink::offline : DeviceLink::needsPairing;
  readings_.online = false;
  readings_.stale = readings_.updatedAt[0] != '\0';
  sampleThisSession_ = false;
  powerAnnounced_ = false;
  powerPending_.reset();
  powerResult_.reset();
  powerId_.fill(0);
  einkCommand_ = EinkCommand::idle;
  einkPending_.reset();
  einkAnnounced_ = false;
  sleepReady_ = false;
  sleepRequest_.fill(0);
  helloSeen_ = false;
  actionEpoch_.fill(0);
  authRequest_.fill(0);
  heartbeat_.fill(0);
  if (action_.front()) {
    actionState_ = ActionState::interrupted;
    ++changes_;
  }
  action_.fill(0);
  actionRequest_.fill(0);
}

void DeviceSession::authRejected() {
  code_.fill(0);
  token_.fill(0);
  disconnected();
  readings_ = {};
  media_ = {};
  historyAt_=0;
  ++changes_;
}

void DeviceSession::updateTelemetryAge(uint32_t now) {
  constexpr uint32_t staleAfter = 5000;
  if (sampleThisSession_ && now - lastTelemetryAt_ >= staleAfter) sampleThisSession_ = false;
  const bool stale = readings_.updatedAt[0] && (link_ != DeviceLink::online || !sampleThisSession_);
  if (readings_.stale != stale) {
    readings_.stale = stale;
    ++changes_;
  }
}

DeviceSession::Request DeviceSession::request() {
  Request id{};
  std::snprintf(id.data(), id.size(), "p32.%08x.%08x", unsigned(bootId_), unsigned(++sequence_));
  return id;
}

bool DeviceSession::timedOut(uint32_t now) const {
  if (link_ == DeviceLink::waitingHello || link_ == DeviceLink::authenticating || link_ == DeviceLink::syncing)
    return now - phaseAt_ > 8000;
  return link_ == DeviceLink::online && heartbeat_.front() && now - heartbeatAt_ > 15000;
}

void DeviceSession::setPowerSettings(PowerSettings value, bool ok) {
  powerCurrent_ = value;
  powerAnnounced_ = false;
  if (powerId_.front() && !powerPending_) powerResult_ = ok;
}

std::optional<PowerSettings> DeviceSession::takePowerSettings() {
  const auto pending = powerPending_;
  powerPending_.reset();
  return pending;
}

void DeviceSession::setEinkSettings(EinkSettings value, bool ok) {
  einkCurrent_ = value;
  einkAnnounced_ = false;
  if (einkCommand_ == EinkCommand::applying)
    einkCommand_ = ok ? EinkCommand::success : EinkCommand::failure;
}

std::optional<EinkSettings> DeviceSession::takeEinkSettings() {
  if (einkCommand_ != EinkCommand::save) return std::nullopt;
  einkCommand_ = EinkCommand::applying;
  auto value = einkPending_;
  einkPending_.reset();
  return value;
}

bool DeviceSession::takeEinkClear() {
  if (einkCommand_ != EinkCommand::clear) return false;
  einkCommand_ = EinkCommand::success;
  return true;
}

DevicePacket DeviceSession::next(uint32_t now, std::time_t utc) {
  if (link_ == DeviceLink::waitingHello && helloSeen_) {
    const bool reconnect = token_.front() != 0;
    authRequest_ = request();
    char payload[110]{};
    if (reconnect) std::snprintf(payload, sizeof(payload), "{\"token\":\"%s\"}", token_.data());
    else if (actionEpoch_.front()) {
      std::snprintf(payload, sizeof(payload), "{\"role\":\"device\",\"code\":\"%s\",\"actionEpoch\":\"%s\"}",
                    code_.data(), actionEpoch_.data());
    } else std::snprintf(payload, sizeof(payload), "{\"role\":\"device\",\"code\":\"%s\"}", code_.data());
    auto packet = makePacket(reconnect ? "auth" : "pair.request", authRequest_.data(), payload, utc);
    if (packet.length) {
      link_ = DeviceLink::authenticating;
      phaseAt_ = now;
    }
    return packet;
  }
  if (link_ != DeviceLink::online) return {};
  if (sleepImage_ && !sleepReady_) {
    sleepReady_ = true;
    return makePacket("sleep.ready", request().data(), "{}", utc);
  }
  if (sleepRequest_.front()) {
    const auto ack = makePacket("sleep.ack", sleepRequest_.data(), sleepSaved_ ? R"({"ok":true})" : R"({"ok":false})", utc);
    sleepRequest_.fill(0);
    return ack;
  }
  if (einkCurrent_ && !einkAnnounced_) {
    char body[80]{};
    std::snprintf(body, sizeof(body), R"({"mode":%u,"fullAfter":%u,"intervalMs":%u})",
                  einkCurrent_->mode, einkCurrent_->fullAfter, einkCurrent_->intervalMs);
    einkAnnounced_ = true;
    return makePacket("eink.ready", request().data(), body, utc);
  }
  if (einkCommand_ == EinkCommand::success || einkCommand_ == EinkCommand::failure) {
    const bool saved = einkCommand_ == EinkCommand::success;
    einkCommand_ = EinkCommand::idle;
    return makePacket("eink.ack", einkId_.data(), saved ? R"({"ok":true})" : R"({"ok":false})", utc);
  }
  if (powerCurrent_ && !powerAnnounced_) {
    const auto& cfg = *powerCurrent_;
    char body[112]{};
    std::snprintf(body, sizeof(body), R"({"minutes":%u,"keepOnline":%s,"keepCharging":%s,"afterDisconnect":%s})",
                  cfg.minutes, cfg.keepOnline ? "true" : "false", cfg.keepCharging ? "true" : "false",
                  cfg.afterDisconnect ? "true" : "false");
    powerAnnounced_ = true;
    return makePacket("power.ready", request().data(), body, utc);
  }
  if (powerResult_) {
    const auto ack = makePacket("power.ack", powerId_.data(), *powerResult_ ? R"({"ok":true})" : R"({"ok":false})", utc);
    powerId_.fill(0);
    powerResult_.reset();
    return ack;
  }
  if (profileRequest_.front() && now - profileRequestAt_ > 8000)
    finishProfileActivation(ProfileActivationState::interrupted);
  if (updateRequest_.front() && now - updateSentAt_ > 8000) {
    updateRequest_.fill(0);
    networkUpdate_.fail(NetworkUpdateState::interrupted);
  }
  if (actionRequest_.front() && now - actionAt_ > 35000) {
    action_.fill(0);
    actionRequest_.fill(0);
    actionState_ = ActionState::interrupted;
    ++changes_;
  }
  if (!heartbeat_.front() && now - heartbeatAt_ >= 9000) {
    heartbeat_ = request();
    heartbeatAt_ = now;
    return makePacket("heartbeat", heartbeat_.data(), "{}", utc);
  }
  if (action_.front() && !actionRequest_.front()) {
    actionRequest_ = request();
    actionAt_ = now;
    char payload[132]{};
    if (actionEpoch_.front()) {
      std::snprintf(payload, sizeof(payload), "{\"id\":\"%s\",\"actionEpoch\":\"%s\"}", action_.data(), actionEpoch_.data());
    } else std::snprintf(payload, sizeof(payload), "{\"id\":\"%s\"}", action_.data());
    return makePacket("action.execute", actionRequest_.data(), payload, utc);
  }
  if (profileActivation_ == ProfileActivationState::pending && !profileRequest_.front()) {
    profileRequest_ = request();
    profileRequestAt_ = now;
    char payload[112]{};
    std::snprintf(payload, sizeof(payload), "{\"id\":\"%s\",\"revision\":%llu}",
                  selectedProfile_.data(), static_cast<unsigned long long>(revision_));
    return makePacket("device.profile.activate", profileRequest_.data(), payload, utc);
  }
  const auto updateState = networkUpdate_.state();
  if (!updateRequest_.front() && (!updateSent_ || now - updateSentAt_ >= 100) &&
      (updateState == NetworkUpdateState::waitingOffer || updateState == NetworkUpdateState::receiving)) {
    updateRequest_ = request();
    updateSentAt_ = now;
    updateSent_ = true;
    char payload[104]{};
    if (updateState == NetworkUpdateState::waitingOffer) {
      std::snprintf(payload, sizeof(payload), "{\"current\":%u}", unsigned(networkUpdate_.current()));
      return makePacket("update.offer", updateRequest_.data(), payload, utc);
    }
    std::snprintf(payload, sizeof(payload), "{\"id\":\"%s\",\"offset\":%u}",
                  networkUpdate_.offer().id.data(), unsigned(networkUpdate_.downloaded()));
    return makePacket("update.chunk", updateRequest_.data(), payload, utc);
  }
  return {};
}

bool DeviceSession::action(Text id) {
  if (link_ != DeviceLink::online || activatingProfile() || action_.front() || !idValid(id)) return false;
  std::copy(id.begin(), id.end(), action_.begin());
  actionState_ = ActionState::pending;
  ++changes_;
  return true;
}

bool DeviceSession::beginUpdate(uint32_t current) {
  if (link_ != DeviceLink::online || activatingProfile() || networkUpdate_.active()) return false;
  cancelUpdate();
  networkUpdate_.begin(current);
  return true;
}

bool DeviceSession::acceptUpdate(const NetworkUpdateOffer& offer) {
  return link_ == DeviceLink::online && networkUpdate_.accept(offer);
}

void DeviceSession::cancelUpdate() {
  updateRequest_.fill(0);
  // Keep the last send time so repeated local taps still meet the request budget.
  networkUpdate_.reset();
}

bool DeviceSession::profileSnapshot(yyjson_doc* document, uint32_t now) {
  const auto payload = yyjson_obj_get(yyjson_doc_get_root(document), "payload");
  const auto version = yyjson_obj_get(payload, "revision");
  const auto profile = yyjson_obj_get(payload, "profile");
  const auto revision = yyjson_get_uint(version);
  if (yyjson_obj_size(payload) != 2 || !profile || !yyjson_is_int(version) ||
      revision == 0 || revision > 9007199254740991ULL || revision <= revision_) return false;
  if (profile_.adopt(document, profile) != ProfileError::none) return false;
  revision_ = revision;
  clearLaunchers();
  clearProfileCatalog();
  if (activatingProfile()) {
    if (profileActivation_ == ProfileActivationState::applying && revision_ >= profileExpectedRevision_ &&
        profile_.id() == selectedProfile_.data()) finishProfileActivation(ProfileActivationState::applied);
    else finishProfileActivation(ProfileActivationState::failed);
  }
  if (link_ == DeviceLink::syncing) {
    link_ = DeviceLink::online;
    readings_.online = true;
    heartbeatAt_ = now;
  }
  updateTelemetryAge(now);
  ++changes_;
  ++profileChanges_;
  return true;
}

bool DeviceSession::receive(Text json, uint32_t now) {
  if (json.empty() || json.size() > maxWireBytes) return false;
  std::unique_ptr<yyjson_doc, decltype(&yyjson_doc_free)> doc(
      yyjson_read_opts(const_cast<char*>(json.data()), json.size(), 0, profile_.allocator_, nullptr), &yyjson_doc_free);
  if (!doc) return false;
  const auto root = yyjson_doc_get_root(doc.get());
  if (!envelope(root)) return false;
  const auto kind = field(root, "type");
  const auto id = field(root, "requestId");
  const auto payload = yyjson_obj_get(root, "payload");

  if (link_ == DeviceLink::waitingHello) {
    const auto mode = field(payload, "mode");
    if (kind != "hello" || (mode != "windows" && mode != "mock")) return false;
    if (const auto rawEpoch = yyjson_obj_get(payload, "actionEpoch")) {
      const auto epoch = asText(rawEpoch);
      if (!hex(epoch, actionEpoch_.size() - 1)) return false;
      std::copy(epoch.begin(), epoch.end(), actionEpoch_.begin());
    }
    readings_.mock = mode == "mock";
    helloSeen_ = true;
    return true;
  }
  if (link_ == DeviceLink::authenticating) {
    if (id != authRequest_.data()) return false;
    if (kind == "error" && field(payload, "code") == "auth_failed") authRejected();
    const auto expected = token_.front() ? "auth" : "pair.response";
    if (kind != expected || field(payload, "role") != "device") return false;
    if (kind == "pair.response") {
      const auto token = field(payload, "token");
      if (!hex(token, 64)) return false;
      std::copy(token.begin(), token.end(), token_.begin());
      code_.fill(0);
    }
    link_ = DeviceLink::syncing;
    phaseAt_ = now;
    return true;
  }
  if (link_ != DeviceLink::syncing && link_ != DeviceLink::online) return false;

  if (kind == "profile.snapshot") {
    if (link_ == DeviceLink::online && yyjson_get_uint(yyjson_obj_get(payload, "revision")) == revision_) return true;
    if (!profileSnapshot(doc.get(), now)) return false;
    doc.release();
  } else if (kind == "power.set") {
    if (!powerAnnounced_ || link_ != DeviceLink::online || !hex(id, 24) || powerId_.front() ||
        !hasKeys(payload, {"minutes", "keepOnline", "keepCharging", "afterDisconnect"})) return false;
    const auto minutes = yyjson_obj_get(payload, "minutes");
    const auto online = yyjson_obj_get(payload, "keepOnline");
    const auto charging = yyjson_obj_get(payload, "keepCharging");
    const auto lost = yyjson_obj_get(payload, "afterDisconnect");
    if (!yyjson_is_uint(minutes) || yyjson_get_uint(minutes) > 1440 ||
        !yyjson_is_bool(online) || !yyjson_is_bool(charging) || !yyjson_is_bool(lost)) return false;
    powerPending_ = PowerSettings{unsigned(yyjson_get_uint(minutes)), yyjson_get_bool(online),
                                  yyjson_get_bool(charging), yyjson_get_bool(lost)};
    std::copy(id.begin(), id.end(), powerId_.begin());
  } else if (kind == "eink.set" || kind == "eink.clear") {
    if (!einkAnnounced_ || link_ != DeviceLink::online || !hex(id, 24) || einkCommand_ != EinkCommand::idle)
      return false;
    if (kind == "eink.clear") {
      if (!hasKeys(payload, {})) return false;
      einkCommand_ = EinkCommand::clear;
    } else {
      if (!hasKeys(payload, {"mode", "fullAfter", "intervalMs"})) return false;
      auto number = [payload](const char* key) -> unsigned {
        auto v = yyjson_obj_get(payload, key);
        return yyjson_is_uint(v) && yyjson_get_uint(v) <= 60000 ? unsigned(yyjson_get_uint(v)) : UINT32_MAX;
      };
      EinkSettings value{number("mode"), number("fullAfter"), number("intervalMs")};
      if (!value.valid()) return false;
      einkPending_ = value;
      einkCommand_ = EinkCommand::save;
    }
    std::copy(id.begin(), id.end(), einkId_.begin());
  } else if (kind == "sleep.image") {
    if (!sleepImage_ || !sleepReady_ || link_ != DeviceLink::online || id.empty() ||
        id.size() >= sleepRequest_.size() || sleepRequest_.front()) return false;
    std::copy(id.begin(), id.end(), sleepRequest_.begin());
    const auto crc = yyjson_obj_get(payload, "crc");
    sleepSaved_ = hasKeys(payload, {"bits", "crc"}) && yyjson_is_str(yyjson_obj_get(payload, "bits")) &&
                  yyjson_is_uint(crc) && yyjson_get_uint(crc) <= UINT32_MAX &&
                  sleepImage_->save(field(payload, "bits"), uint32_t(yyjson_get_uint(crc)));
  } else if (kind == "device.profile.catalog") {
    const auto version = yyjson_obj_get(payload, "revision");
    if (!hasKeys(payload, {"revision", "activeId", "profiles"}) || !yyjson_is_uint(version) ||
        yyjson_get_uint(version) == 0) return false;
    if (link_ != DeviceLink::online || yyjson_get_uint(version) != revision_) return true;
    const auto active = field(payload, "activeId");
    if (active != profile_.id() || !validCatalogProfiles(catalogProfiles(doc.get()), active)) return false;
    yyjson_doc_free(profileCatalogDocument_);
    profileCatalogDocument_ = doc.release();
    ++profileCatalogChanges_;
  } else if (kind == "device.launchers") {
    const auto revision = yyjson_obj_get(payload, "revision");
    if (!hasKeys(payload, {"revision", "items"}) || !yyjson_is_uint(revision) || yyjson_get_uint(revision) == 0) return false;
    if (link_ != DeviceLink::online || yyjson_get_uint(revision) != revision_) return true;
    if (!validLaunchers(launchersIn(doc.get()))) return false;
    yyjson_doc_free(launcherDocument_);
    launcherDocument_ = doc.release();
    ++launcherChanges_;
  } else if (kind == "telemetry.snapshot") {
    decltype(readings_.metrics) values{};
    std::array<char, 12> updatedAt{};
    const auto metrics = yyjson_obj_get(payload, "metrics");
    if (!yyjson_is_obj(metrics) || !telemetryTime(field(root, "timestamp"), updatedAt)) return false;
    for (size_t i = 0; i < values.size(); ++i) {
      const auto reading = yyjson_obj_get(metrics, metricSources[i]);
      const auto value = yyjson_obj_get(reading, "value");
      if (field(reading, "status") == "ok" && yyjson_is_num(value)) {
        const double parsed = yyjson_get_num(value);
        const auto metric = static_cast<MetricKey>(i + 1);
        const auto unit = metricUnit(metric);
        if (unit == MetricUnit::link) {
          if (parsed == 0 || parsed == 1) values[i] = parsed;
        } else if (unit == MetricUnit::power) {
          if (parsed == 0 || parsed == 1 || parsed == 2) values[i] = parsed;
        } else if (unit == MetricUnit::minutes) {
          if (parsed >= 0 && parsed < (uint64_t{1} << 49) && parsed == std::trunc(parsed)) values[i] = parsed;
        } else if (metric == MetricKey::cpuFrequency) {
          if (parsed > 0 && parsed < (uint64_t{1} << 32) && parsed == std::trunc(parsed)) values[i] = parsed;
        } else if (unit == MetricUnit::mhz || unit == MetricUnit::rpm) {
          if (parsed >= 0 && parsed <= 100000 && parsed == std::trunc(parsed)) values[i] = parsed;
        } else if (unit == MetricUnit::celsius) {
          if (parsed >= -273.15 && parsed <= 1000) values[i] = std::floor(parsed * 10 + 0.5) / 10;
        } else if (unit == MetricUnit::percent) {
          if (parsed >= 0 && parsed <= 100) values[i] = std::round(parsed);
        } else {
          const double max = unit == MetricUnit::watts ? 100000 : uint64_t{1} << (unit == MetricUnit::gib ? 34 : 44);
          if (parsed >= 0 && parsed <= max) values[i] = std::round(parsed * 10) / 10;
        }
      }
    }
    auto metricValue = [&](MetricKey k) -> std::optional<double>& { return values[size_t(k) - 1]; };
    const auto total = metricValue(MetricKey::diskTotal), free = metricValue(MetricKey::diskFree);
    if (total && free && *total > 0 && *free <= *total)
      metricValue(MetricKey::diskUsed) = std::round(100 * (1 - *free / *total));
    if (!historyAt_ || now - historyAt_ >= 5000) {
      for (size_t i = 0; i < values.size(); ++i) {
        auto& row = history_[i];
        if (!historyAt_) row.fill(NAN);
        std::move(row.begin() + 1, row.end(), row.begin());
        row.back() = float(values[i].value_or(NAN));
      }
      historyAt_ = now;
      readings_.history = &history_;
      for (size_t i = 0; i < profile_.pageCount(); ++i) {
        for (size_t j = 0; j < profile_.page(i)->widgetCount; ++j)
          if (profile_.widget(i, j)->kind == WidgetKind::history) {
            ++changes_;
            break;
          }
      }
    }
    const auto offset = yyjson_obj_get(payload, "utcOffsetMinutes");
    if (yyjson_is_int(offset) && yyjson_get_sint(offset) >= -720 && yyjson_get_sint(offset) <= 840)
      readings_.utcOffsetMinutes = yyjson_get_int(offset);
    const auto media = yyjson_obj_get(payload, "media");
    if (yyjson_is_obj(media)) {
      bool changed = !readings_.media;
      auto copy = [&](auto& dest, Text src) {
        if (src.size() >= dest.size()) {
          size_t n = dest.size() - 1;
          while (n && (uint8_t(src[n]) & 192) == 128) --n;
          src = src.substr(0, n);
        }
        if (Text(dest.data()) != src) {
          if (!src.empty()) std::memcpy(dest.data(), src.data(), src.size());
          dest[src.size()] = 0;
          changed = true;
        }
      };
      copy(media_.title, field(media, "title"));
      copy(media_.artist, field(media, "artist"));
      copy(media_.album, field(media, "album"));
      copy(media_.source, field(media, "source"));
      const auto seconds = [&](const char* key) {
        auto v = yyjson_obj_get(media, key);
        return yyjson_is_int(v) && yyjson_get_uint(v) <= 31536000 ? yyjson_get_int(v) : -1;
      };
      int position = seconds("position"), duration = seconds("duration");
      if (position >= 0) position -= position % 5;
      bool playing = yyjson_get_bool(yyjson_obj_get(media, "playing"));
      changed |= media_.position != position || media_.duration != duration || media_.playing != playing;
      media_.position = position;
      media_.duration = duration;
      media_.playing = playing;
      const auto id = field(media, "coverId");
      if (id != Text(media_.coverId.data())) {
        if (!id.empty() && id.size() < media_.coverId.size() &&
            readBase64(field(media, "cover"), media_.cover.size(), [&](size_t i, uint8_t v) {
              media_.cover[i] = v;
              return true;
            }))
          copy(media_.coverId, id);
        else
          copy(media_.coverId, {});
      }
      if (changed) ++changes_;
      readings_.media = &media_;
    } else if (readings_.media) {
      readings_.media = nullptr;
      ++changes_;
    }
    size_t cpuCount = 0;
    bool cpusChanged = false;
    size_t index, count;
    Value key, sample;
    yyjson_obj_foreach(metrics, index, count, key, sample) {
      const auto cpu = parseLogicalCPUSource(asText(key));
      if (!cpu || field(sample, "status") != "ok") continue;
      const auto value = yyjson_obj_get(sample, "value");
      if (!yyjson_is_num(value)) continue;
      const double percent = yyjson_get_num(value);
      if (!(percent >= 0 && percent <= 100)) continue;
      if (cpuCount == logicalCPUs_.size()) {
        cpuCount = 0;
        break;
      }
      const LogicalCPUReading next{*cpu, uint8_t(std::round(percent))};
      cpusChanged |= cpuCount >= readings_.logicalCPUCount || !(logicalCPUs_[cpuCount] == next);
      logicalCPUs_[cpuCount++] = next;
    }
    if (cpusChanged || cpuCount != readings_.logicalCPUCount ||
        values != readings_.metrics || readings_.sampleMock != readings_.mock ||
        (link_ != DeviceLink::online && updatedAt != readings_.updatedAt)) ++changes_;
    readings_.logicalCPUs = logicalCPUs_.data();
    readings_.logicalCPUCount = cpuCount;
    readings_.metrics = values;
    readings_.updatedAt = updatedAt;
    readings_.sampleMock = readings_.mock;
    lastTelemetryAt_ = now;
    sampleThisSession_ = true;
    updateTelemetryAge(now);
  } else if (kind == "heartbeat" && !id.empty() && id == heartbeat_.data()) {
    heartbeat_.fill(0);
  } else if (!id.empty() && id == profileRequest_.data()) {
    const auto revision = yyjson_obj_get(payload, "revision");
    if (profileActivation_ == ProfileActivationState::pending && kind == "device.profile.activated" &&
        hasKeys(payload, {"id", "revision"}) && field(payload, "id") == selectedProfile_.data() &&
        yyjson_is_uint(revision) && yyjson_get_uint(revision) > revision_ && yyjson_get_uint(revision) <= 9007199254740991ULL) {
      profileExpectedRevision_ = yyjson_get_uint(revision);
      profileActivation_ = ProfileActivationState::applying;
    } else finishProfileActivation(ProfileActivationState::failed);
  } else if (!id.empty() && id == updateRequest_.data()) {
    updateRequest_.fill(0);
    if (kind == "error") {
      const auto code = field(payload, "code");
      const bool missing = code == "update_unavailable" || code == "forbidden" || code == "unknown_type";
      networkUpdate_.fail(missing ? NetworkUpdateState::unavailable : NetworkUpdateState::invalid);
    } else if (kind == "update.offer" && hasKeys(payload, {"id", "header"}) &&
               networkUpdate_.state() == NetworkUpdateState::waitingOffer) {
      networkUpdate_.gotOffer(field(payload, "id"), field(payload, "header"));
    } else if (kind == "update.chunk" && hasKeys(payload, {"id", "offset", "data"}) &&
               networkUpdate_.state() == NetworkUpdateState::receiving) {
      const auto offset = yyjson_obj_get(payload, "offset");
      if (!yyjson_is_uint(offset) || yyjson_get_uint(offset) > std::numeric_limits<uint32_t>::max())
        networkUpdate_.fail(NetworkUpdateState::invalid);
      else networkUpdate_.gotChunk(field(payload, "id"), uint32_t(yyjson_get_uint(offset)), field(payload, "data"));
    } else {
      networkUpdate_.fail(NetworkUpdateState::invalid);
    }
  } else if (!id.empty() && id == actionRequest_.data()) {
    if (kind == "action.started" && field(payload, "id") == action_.data()) {
      actionState_ = ActionState::running;
      ++changes_;
    } else if (kind == "error" || ((kind == "action.completed" || kind == "action.failed") &&
                                  field(payload, "id") == action_.data())) {
      actionState_ = kind == "action.completed" ? ActionState::completed : ActionState::failed;
      action_.fill(0);
      actionRequest_.fill(0);
      ++changes_;
    }
  }
  return true;
}

}  // namespace pocket
