#include <pocket32/bridge_setup.hpp>
#include <pocket32/connection_status.hpp>
#include <pocket32/device_session.hpp>
#include <pocket32/sleep_image.hpp>

#include <charconv>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <iterator>
#include <string>

using namespace pocket;
using namespace std::literals;

void check(bool ok, const char* message) {
  if (!ok) {
    std::cerr << message << '\n';
    std::exit(1);
  }
}

std::string envelope(std::string_view kind, std::string_view payload, std::string_view id = {}) {
  std::string out = R"({"v":1,"timestamp":"2026-11-29T12:00:00Z","type":")";
  out += kind;
  out += '"';
  if (!id.empty()) {
    out += R"(,"requestId":")";
    out += id;
    out += '"';
  }
  return out + ",\"payload\":" + std::string(payload) + "}";
}

std::string requestId(DevicePacket packet) {
  std::string data(packet.text.data(), packet.length);
  constexpr auto field = "\"requestId\":\""sv;
  auto start = data.find(field);
  check(start != data.npos, "outbound envelope has a request ID");
  start += field.size();
  return data.substr(start, data.find('"', start) - start);
}

void testSleepImage(const std::string& json) {
  struct Files : ProfileCacheStorage {
    std::array<std::string, 2> data;
    bool truncate = false;
    std::optional<size_t> read(size_t slot, char* buffer, size_t capacity) override {
      const auto& file = data.at(slot - sleepSlot);
      if (file.empty()) return std::nullopt;
      check(file.size() <= capacity, "buffer capacity");
      std::copy(file.begin(), file.end(), buffer);
      return file.size();
    }
    bool write(size_t slot, std::string_view header, std::string_view body, ProfileSlotWrite mode) override {
      auto& file = data.at(slot - sleepSlot);
      if (mode == ProfileSlotWrite::create && !file.empty()) return false;
      file = std::string(header) + std::string(body);
      if (truncate) file.resize(8);
      return true;
    }
  } files;
  std::string scratch(ProfileCache::bufferSize, ' ');
  SleepImage image(files, scratch.data());
  Profile profile;
  DeviceSession device(profile, 42);
  device.useSleepImage(image);
  constexpr std::time_t utc = 1795953600;
  check(device.pairingCode("1234abcdef00"), "start sleep test");
  device.connected(1);
  check(device.receive(envelope("hello", R"({"mode":"mock"})"), 2), "hello");
  auto pair = device.next(2, utc);
  check(device.receive(envelope("pair.response", R"({"role":"device","token":")" + std::string(64, 'a') + R"("})", requestId(pair)), 3), "authenticate");
  check(device.receive(envelope("profile.snapshot", "{\"profile\":" + json + ",\"revision\":1}"), 4), "sync");
  check(std::string(device.next(5, utc).text.data()).find("sleep.ready") != std::string::npos, "announce capability");
  check(device.receive(envelope("sleep.ready", "{}", "ready"), 5), "ignore capability echo");
  const auto tx = "0123456789abcdef01234567";
  device.setPowerSettings({});
  check(std::string(device.next(5, utc).text.data()).find("power.ready") != std::string::npos, "announce power settings");
  check(!device.receive(envelope("power.set", R"({"minutes":1441,"keepOnline":true,"keepCharging":false,"afterDisconnect":true})", tx), 5), "reject long sleep interval");
  check(device.receive(envelope("power.set", R"({"minutes":17,"keepOnline":true,"keepCharging":false,"afterDisconnect":true})", tx), 5), "receive sleep settings");
  const auto pendingPower = device.takePowerSettings();
  check(pendingPower && pendingPower->minutes == 17 && !pendingPower->keepCharging && !device.next(5, utc).length, "wait for storage");
  device.setPowerSettings(*pendingPower);
  check(std::string(device.next(5, utc).text.data()).find("power.ready") != std::string::npos, "reannounce sleep settings");
  check(requestId(device.next(5, utc)) == tx, "power acknowledgement");
  check(device.receive(envelope("power.set", R"({"minutes":0,"keepOnline":false,"keepCharging":false,"afterDisconnect":false})", tx), 5) &&
        device.takePowerSettings().has_value(), "request never sleep");
  device.setPowerSettings(*pendingPower, false);
  check(std::string(device.next(5, utc).text.data()).find(R"("minutes":17)") != std::string::npos, "restore old settings after SD failure");
  check(std::string(device.next(5, utc).text.data()).find(R"("ok":false)") != std::string::npos, "report SD failure");
  device.setEinkSettings({0, 12, 0});
  check(std::string(device.next(5, utc).text.data()).find("eink.ready") != std::string::npos, "announce refresh settings");
  check(!device.receive(envelope("eink.set", R"({"mode":3,"fullAfter":301,"intervalMs":0})", tx), 5), "reject excessive limit");
  check(device.receive(envelope("eink.set", R"({"mode":2,"fullAfter":300,"intervalMs":2000})", tx), 5), "configure refresh");
  auto settings = device.takeEinkSettings();
  check(settings && settings->mode == 2 && settings->intervalMs == 2000 && !device.takeEinkSettings(), "consume once");
  check(!device.next(5, utc).length, "no premature acknowledgement");
  device.setEinkSettings(*settings);
  check(std::string(device.next(5, utc).text.data()).find("eink.ready") != std::string::npos, "report applied settings");
  check(requestId(device.next(5, utc)) == tx, "confirm save");
  check(device.receive(envelope("eink.clear", "{}", tx), 5) && device.takeEinkClear() && !device.takeEinkClear(), "manual clear");
  check(requestId(device.next(5, utc)) == tx, "confirm clear");
  MonoFrame frame;
  check(!image.render(frame), "default fallback");
  auto transfer = [&](std::string bits, uint32_t crc, bool success) {
    auto payload = R"({"bits":")" + bits + R"(","crc":)" + std::to_string(crc) + "}";
    check(device.receive(envelope("sleep.image", payload, tx), 6), "sleep transfer");
    auto ack = device.next(6, utc);
    check(requestId(ack) == tx && std::string(ack.text.data()).find(success ? "true" : "false") != std::string::npos, "verified acknowledgement");
    check(device.receive(envelope("sleep.ack", "{}", tx), 6), "ignore acknowledgement echo");
  };
  transfer("AA==", 1, false);
  transfer(std::string(64000, '/'), 42, false);
  transfer(std::string(64000, '/'), 3826628422u, true);
  check(image.render(frame) && frame.bytes().front() == 255 && frame.bytes().back() == 255, "full portrait raster");
  files.truncate = true;
  transfer("", 0, false);
  check(image.render(frame), "interrupted reset preserves picture");
  files.truncate = false;
  transfer("", 0, true);
  check(!image.render(frame), "reset persists across reads");
  files.data[1].back() ^= 1;
  check(image.render(frame), "bad reset header falls back to previous picture");
  files.data[0].back() ^= 1;
  check(!image.render(frame), "bad picture CRC falls back to standard screen");
}

void testProfileActivation(const std::string& json, const std::filesystem::path& fixturePath) {
  Profile profile;
  DeviceSession device(profile, 43);
  constexpr std::time_t utc = 1795953600;
  constexpr auto hello = R"({"mode":"mock"})";
  check(device.pairingCode("1234abcdef00"), "start profile-switch test pairing");
  device.connected(1);
  check(device.receive(envelope("hello", hello), 2), "switch test hello");
  auto pair = device.next(2, utc);
  const auto token = std::string(64, 'a');
  check(device.receive(envelope("pair.response", "{\"role\":\"device\",\"token\":\"" + token + "\"}", requestId(pair)), 3),
        "authenticate for profile switching");
  check(device.receive(envelope("profile.snapshot", "{\"profile\":" + json + ",\"revision\":1}"), 4),
        "install initial profile");
  check(!device.beginProfileActivation("games"), "activation requires a published device catalogue");

  std::ifstream file(fixturePath);
  const std::string catalog{std::istreambuf_iterator<char>(file), {}};
  check(device.receive(envelope("device.profile.catalog", catalog), 5) &&
        device.availableProfileCount() == 2 && device.availableProfile(1)->id == "games", "validate the catalogue");
  check(device.beginProfileActivation("games") && !device.action("demo.ping"), "suspend actions while selecting a profile");
  auto request = device.next(6, utc);
  const std::string packet(request.text.data(), request.length);
  check(packet.find("device.profile.activate") != packet.npos && packet.find("\"revision\":1") != packet.npos,
        "selection contains the installed revision");
  check(device.receive(envelope("device.profile.activated", R"({"id":"games","revision":2})", requestId(request)), 7) &&
        !device.action("demo.ping"), "an acknowledgement alone cannot enable actions");

  std::string games = json;
  const auto pos = games.find(R"("desk")");
  check(pos != games.npos, "fixture has the old profile id");
  games.replace(pos, 6, R"("games")");
  check(device.receive(envelope("profile.snapshot", "{\"profile\":" + games + ",\"revision\":2}"), 8) &&
        device.profileActivation() == ProfileActivationState::applied && profile.id() == "games", "apply the matching snapshot");
  check(device.availableProfileCount() == 0 && device.action("demo.ping"), "discard the stale catalogue after installation");
  device.disconnected();
  check(device.availableProfileCount() == 0 && profile.id() == "games", "retain the active profile if connection is lost");
}

void testRestoredToken() {
  Profile profile;
  DeviceSession device(profile, 44);
  const std::string token(64, 'a');
  check(!device.restoreToken(std::string(64, 'x')) && !device.canConnect(), "reject invalid stored credentials");
  check(device.restoreToken(token) && device.deviceToken() == token, "restore the stored device token");
  device.connected(1);
  check(device.receive(envelope("hello", R"({"mode":"mock"})"), 2), "restored connection receives hello");
  const auto auth = device.next(2, 1795953600);
  const std::string_view wire(auth.text.data(), auth.length);
  check(wire.find(R"("type":"auth")") != wire.npos && wire.find(token) != wire.npos,
        "saved token resumes through normal authentication");
  check(!device.receive(envelope("error", R"({"code":"auth_failed"})", requestId(auth)), 3) &&
        device.deviceToken().empty() && !device.canConnect(), "revoked saved token is discarded by the session");
}

void testFirstProfileTimeout(const std::string& json) {
  Profile profile;
  DeviceSession device(profile, 45);
  const std::string token(64, 'b');
  constexpr uint32_t authorizedAt = UINT32_MAX - 1000;
  constexpr std::time_t utc = 1795953600;
  const auto hello = envelope("hello", R"({"mode":"mock"})");
  check(profile.load(json) == ProfileError::none && device.restoreToken(token), "load the offline profile and saved token");
  device.connected(authorizedAt - 2);
  check(device.receive(hello, authorizedAt - 1), "receive the first hello");
  auto auth = device.next(authorizedAt - 1, utc);
  check(device.receive(envelope("auth", R"({"role":"device"})", requestId(auth)), authorizedAt) &&
        device.link() == DeviceLink::syncing, "wait for the profile after authentication");
  check(device.receive(envelope("telemetry.snapshot", R"({"metrics":{}})"), authorizedAt + 7999),
        "telemetry can arrive while the first profile is missing");
  check(!device.timedOut(authorizedAt + 8000) && device.timedOut(authorizedAt + 8001),
        "telemetry cannot extend the first profile timeout across clock wrap");
  device.disconnected();
  check(device.link() == DeviceLink::offline && profile.id() == "desk" && device.deviceToken() == token &&
        !device.action("demo.ping"), "retain the offline layout and accept no action after sync fails");
  device.connected(authorizedAt + 9000);
  check(device.receive(hello, authorizedAt + 9001), "receive hello on retry");
  auth = device.next(authorizedAt + 9001, utc);
  check(device.receive(envelope("auth", R"({"role":"device"})", requestId(auth)), authorizedAt + 9002) &&
        device.receive(envelope("profile.snapshot", "{\"profile\":" + json + ",\"revision\":1}"), authorizedAt + 9003) &&
        device.link() == DeviceLink::online, "reconnect with the saved token and install the new snapshot");
}

void testActionEpoch() {
  Profile profile;
  DeviceSession device(profile, 46);
  check(device.pairingCode("1234abcdef00"), "set LAN pairing code");
  device.connected(1);
  const auto hello = envelope("hello", R"({"mode":"mock","actionEpoch":"0123456789abcdef0123456789abcdef"})");
  check(device.receive(hello, 2), "accept LAN action epoch");
  auto packet = device.next(2, 1795953600);
  check(std::string_view(packet.text.data(), packet.length).find(R"("actionEpoch":"0123456789abcdef0123456789abcdef")") !=
        std::string_view::npos, "echo action epoch when pairing");
}

void testHostSwitchClearsSession(const std::string& json) {
  Profile profile;
  DeviceSession device(profile, 45);
  check(device.restoreToken(std::string(64, 'a')), "install the first host token");
  device.connected(1);
  check(device.receive(envelope("hello", R"({"mode":"mock"})"), 2), "the first host uses Mock Mode");
  const auto auth = device.next(2, 1795953600);
  check(device.receive(envelope("auth", R"({"role":"device"})", requestId(auth)), 3) &&
        device.receive(envelope("profile.snapshot", "{\"profile\":" + json + ",\"revision\":1}"), 4),
        "first host is authorized and has a published profile");
  check(device.action("demo.ping"), "first host has an action waiting for acknowledgement");
  const auto action = device.next(5, 1795953600);
  check(std::string_view(action.text.data(), action.length).find("action.execute") != std::string_view::npos,
        "action belongs to the first host");
  device.resetHost();
  check(device.deviceToken().empty() && !device.canConnect() && device.link() == DeviceLink::needsPairing &&
        !device.readings().mock && device.actionState() == ActionState::idle,
        "switching hosts discards the previous token, readings and actions");
  check(!device.action("demo.ping") && device.next(6, 1795953600).length == 0,
        "the previous host's action cannot migrate to the next connection");
  check(device.restoreToken(std::string(64, 'b')) && device.deviceToken() == std::string(64, 'b'),
        "the active session only retains the selected host's credentials");
}

int probeDeviceSession() {
  Profile profile;
  DeviceSession device(profile, 1);
  uint32_t now = 0;
  for (std::string line; std::getline(std::cin, line);) {
    ++now;
    const auto separator = line.find(' ');
    const auto command = std::string_view(line).substr(0, separator);
    const auto payload = separator == line.npos ? std::string_view{} : std::string_view(line).substr(separator + 1);
    if (command == "pair") std::cout << (device.pairingCode(payload) ? "ok" : "rejected");
    else if (command == "connect") {
      device.connected(now);
      std::cout << "ok";
    } else if (command == "disconnect") {
      device.disconnected();
      std::cout << "ok";
    } else if (command == "receive") {
      if (payload.empty()) return 1;
      size_t length = 0;
      const auto end = payload.data() + payload.size();
      const auto parsed = std::from_chars(payload.data(), end, length);
      if (parsed.ec != std::errc{} || parsed.ptr != end || length > maxWireBytes) return 1;
      std::string wire(length, '\0');
      if (!std::cin.read(wire.data(), static_cast<std::streamsize>(length)) || std::cin.get() != '\n') return 1;
      std::cout << (device.receive(wire, now) ? "ok" : "rejected");
    } else if (command == "packet") {
      const auto packet = device.next(now, std::time(nullptr));
      std::cout.write(packet.text.data(), static_cast<std::streamsize>(packet.length));
    } else if (command == "tick") {
      now += 100;
      std::cout << "ok";
    } else if (command == "update.begin") {
      uint32_t current = 0;
      if (payload.empty()) return 1;
      const auto end = payload.data() + payload.size();
      const auto parsed = std::from_chars(payload.data(), end, current);
      if (parsed.ec != std::errc{} || parsed.ptr != end) return 1;
      std::cout << (device.beginUpdate(current) ? "ok" : "rejected");
    } else if (command == "update.accept") {
      std::cout << (device.acceptUpdate(device.networkUpdate().offer()) ? "ok" : "rejected");
    } else if (command == "update.save") {
      auto package = device.takeUpdate();
      if (!package || payload.empty()) return 1;
      std::ofstream output(std::string(payload), std::ios::binary);
      std::array<uint8_t, updateChunkSize> bytes{};
      for (uint32_t offset = 0; offset < package.size();) {
        const auto count = std::min<size_t>(bytes.size(), package.size() - offset);
        if (!package.read(offset, bytes.data(), count)) return 1;
        output.write(reinterpret_cast<const char*>(bytes.data()), static_cast<std::streamsize>(count));
        offset += uint32_t(count);
      }
      output.close();
      if (!output) return 1;
      std::cout << "ok";
    } else if (command == "action") std::cout << (device.action(payload) ? "ok" : "rejected");
    else if (command == "state") {
      const auto link = device.link();
      const auto action = device.actionState();
      const auto widget = profile.widget(0, 0);
      const auto& readings = device.readings();
      const bool freshSample = readings.mock && readings.sampleMock && !readings.stale && readings.metrics[0].has_value();
      std::cout << (link == DeviceLink::online ? "online" : link == DeviceLink::needsPairing ? "needs-pairing" : "offline")
                << ' ' << profile.id() << ' ' << (widget ? widget->fontSize : 0)
                << ' ' << (freshSample ? "sample" : "no-sample")
                << ' ' << (action == ActionState::idle ? "idle" : action == ActionState::completed ? "completed" : "other")
                << ' ' << (device.deviceToken().empty() ? "no-token" : "token");
    } else return 1;
    std::cout << std::endl;
  }
  return std::cin.bad() ? 1 : 0;
}

int main(int argc, char** argv) {
  if (argc == 2 && std::string_view(argv[1]) == "--wire") return probeDeviceSession();
  check(argc == 2, "default profile fixture");
  std::ifstream input(argv[1]);
  const std::string json{std::istreambuf_iterator<char>(input), {}};
  testSleepImage(json);
  testProfileActivation(json, std::filesystem::path(argv[1]).parent_path() / "testdata/device-profile-catalog.json");
  testRestoredToken();
  testFirstProfileTimeout(json);
  testActionEpoch();
  testHostSwitchClearsSession(json);
  Profile profile;
  DeviceSession device(profile, 42);
  constexpr std::time_t utc = 1795953600;
  const auto hello = envelope("hello", R"({"mode":"mock"})");
  const auto token = std::string(64, 'a');
  check(profile.load(json) == ProfileError::none && !device.action("demo.ping"), "offline profile grants no action permission");
  check(!device.canConnect(), "does not connect without enrolment");
  check(!device.pairingCode("abc") && device.pairingCode("1234abcdef00"), "strict code format");
  device.connected(0);
  check(device.receive(hello, 0), "accept hello");
  auto pair = device.next(0, utc);
  check(std::string_view(pair.text.data(), pair.length).find("pair.request") != std::string_view::npos, "responds with pair");
  check(!device.receive(envelope("error", R"({"code":"auth_failed"})", requestId(pair)), 1) &&
        device.link() == DeviceLink::needsPairing && canImportBridgeSetup(true, false, false, device.deviceToken()),
        "a rejected first pairing can be retried from the card");
  check(bridgeStatusLabel(device.link(), true, false) == "Введите код Bridge", "show a new code is required");
  check(device.pairingCode("abcd12345678"), "accept a replacement pairing code");
  check(bridgeStatusLabel(device.link(), false, false) == "Нет подключения к Wi-Fi" &&
        bridgeStatusLabel(device.link(), true, false) == "Нет связи с Bridge",
        "distinguish Wi-Fi from Bridge reachability before a new attempt");
  device.connected(1);
  check(device.receive(hello, 2), "accept hello after retry");
  pair = device.next(2, utc);
  check(device.receive(envelope("pair.response", "{\"role\":\"device\",\"token\":\"" + token + "\"}", requestId(pair)), 3),
        "use the matching pairing response");
  check(device.link() == DeviceLink::syncing && !device.action("demo.ping") &&
        !canImportBridgeSetup(true, false, false, device.deviceToken()), "protect the paired slot while syncing");
  check(bridgeStatusLabel(device.link(), true, false) == "Подключение к Bridge", "show the handshake in progress");
  check(device.receive(envelope("profile.snapshot", "{\"profile\":" + json + ",\"revision\":1}"), 4),
        "apply a real shared profile from an envelope");
  check(device.link() == DeviceLink::online && profile.id() == "desk" && device.profileChanges() == 1,
        "online only after installing a profile");
  check(bridgeStatusLabel(device.link(), true, true) == "На связи · Mock Mode" &&
        bridgeStatusLabel(device.link(), true, false) == "Bridge на связи", "show the mode of an online Bridge");
  std::ifstream launchers(std::filesystem::path(argv[1]).parent_path() / "testdata/device-launchers.json");
  const std::string launcherFixture{std::istreambuf_iterator<char>(launchers), {}};
  const auto catalog = envelope("device.launchers", launcherFixture);
  check(device.receive(catalog, 5) && device.launcherCount(LauncherSection::applications) == 1 &&
        device.launcher(LauncherSection::applications, 0)->id == "demo.ping" &&
        device.launcherCount(LauncherSection::media) == 1, "read allowed launcher categories");
  check(!device.receive(envelope("device.launchers",
        R"({"revision":1,"items":[{"id":"demo.ping","label":"Bad","kind":"application","path":"secret"}]})"), 5) &&
        device.launcherCount(LauncherSection::applications) == 1, "malformed launchers preserve the previous catalog");
  check(device.receive(envelope("device.launchers", R"({"revision":2,"items":[]})"), 5) &&
        device.launcherCount(LauncherSection::applications) == 1, "ignore a catalog for an unseen profile");
  check(device.receive(envelope("device.launchers", R"({"revision":1,"items":[]})"), 5) &&
        device.launcherCount(LauncherSection::applications) == 0, "remove revoked launchers");
  check(device.receive(catalog, 5), "refresh the local launcher list");

  check(device.receive(envelope("telemetry.snapshot",
        R"({"mode":"mock","utcOffsetMinutes":180,"media":{"title":"Тест","position":39,"duration":211,"playing":true},"metrics":{"cpu.frequency.mhz":{"status":"ok","value":4300},"cpu.logical.0.0.percent":{"status":"unavailable"},"cpu.logical.1.0.percent":{"status":"ok","value":57.4},"cpu.logical.01.0.percent":{"status":"ok","value":75},"cpu.percent":{"status":"ok","value":43.2},"gpu.percent":{"status":"unavailable"},"gpu.vram.percent":{"status":"ok","value":75.5},"ram.total.gib":{"status":"ok","value":128.48},"ram.used.gib":{"status":"ok","value":0},"ram.available.gib":{"status":"ok","value":-1},"disk.system.total.gib":{"status":"ok","value":1024.49},"disk.system.free.gib":{"status":"ok","value":0},"disk.system.read.mibps":{"status":"ok","value":120.48},"disk.system.write.mibps":{"status":"ok","value":0},"network.recv.mibps":{"status":"ok","value":2.25},"network.send.mibps":{"status":"ok","value":0},"network.link":{"status":"ok","value":0},"system.uptime.min":{"status":"ok","value":3067},"system.power.state":{"status":"ok","value":2},"system.battery.percent":{"status":"ok","value":73}}})"), 5),
        "read telemetry");
  const auto* playing=device.readings().media;
  check(playing && std::string_view(playing->title.data())=="Тест" && playing->position==35 &&
        playing->duration==211 && playing->playing && device.readings().utcOffsetMinutes==180, "media session and time zone");
  check(device.readings().metrics[0] == 43 && !device.readings().metrics[2], "use real sample status and value");
  check(device.readings().metrics[3] == 76,
        "read dedicated GPU memory separately from GPU load");
  check(device.readings().metrics[4] == 128.5 && device.readings().metrics[5] == 0 && !device.readings().metrics[6],
        "round valid memory volumes, keep zero, and reject negative values");
  check(device.readings().metrics[static_cast<size_t>(MetricKey::diskTotal) - 1] == 1024.5 &&
        device.readings().metrics[static_cast<size_t>(MetricKey::diskFree) - 1] == 0,
        "read disk capacity and preserve a measured zero for a full disk");
  check(device.readings().metrics[static_cast<size_t>(MetricKey::diskRead) - 1] == 120.5 &&
        device.readings().metrics[static_cast<size_t>(MetricKey::diskWrite) - 1] == 0,
        "read independent fractional read and zero write rates");
  check(device.readings().metrics[static_cast<size_t>(MetricKey::networkReceive) - 1] == 2.3 &&
        device.readings().metrics[static_cast<size_t>(MetricKey::networkSend) - 1] == 0 &&
        device.readings().metrics[static_cast<size_t>(MetricKey::networkLink) - 1] == 0,
        "read network speed and preserve a disconnected link state");
  check(device.readings().metrics[static_cast<size_t>(MetricKey::systemUptime) - 1] == 3067 &&
        device.readings().metrics[static_cast<size_t>(MetricKey::systemPower) - 1] == 2 &&
        device.readings().metrics[static_cast<size_t>(MetricKey::systemBattery) - 1] == 73,
        "read uptime without percentage clamping, charging state and battery percentage");
  check(device.readings().logicalCPUCount == 1 && device.readings().logicalCPUs[0] == LogicalCPUReading{{1, 0}, 57},
        "keep only valid logical CPU measurements");
  check(device.readings().metrics[static_cast<size_t>(MetricKey::cpuFrequency) - 1] == 4300,
        "decode CPU frequency as an integer number of megahertz");
  check(std::string_view(device.readings().updatedAt.data()) == "29.11 12:00" && !device.readings().stale,
        "record the Bridge sample time in UTC");
  device.updateTelemetryAge(5004);
  check(!device.readings().stale, "sample is current just before its deadline");
  device.updateTelemetryAge(5005);
  check(device.readings().stale && device.readings().online, "a silent telemetry stream is stale even on a live link");
  device.updateTelemetryAge(6);
  check(device.readings().stale, "an old sample does not become fresh after the monotonic counter wraps");
  check(device.beginUpdate(1), "explicit action begins an update query");
  const auto offer = device.next(5, utc);
  check(std::string_view(offer.text.data(), offer.length).find("update.offer") != std::string_view::npos, "send current build query");
  check(device.receive(envelope("error", R"({"code":"update_unavailable","message":"No update"})", requestId(offer)), 5) &&
        device.networkUpdate().state() == NetworkUpdateState::unavailable, "unavailable update does not interrupt the session");
  check(device.beginUpdate(1), "query can be retried");
  check(!device.next(6, utc).length, "respect protocol request pacing after cancelling");
  const auto pending = device.next(105, utc);
  device.cancelUpdate();
  check(device.receive(envelope("error", R"({"code":"update_unavailable","message":"No update"})", requestId(pending)), 106) &&
        device.networkUpdate().state() == NetworkUpdateState::idle, "ignore replies to a cancelled query");

  const auto fixture = [argv](const char* name) {
    std::ifstream file(std::filesystem::path(argv[1]).parent_path() / "testdata" / name);
    return std::string(std::istreambuf_iterator<char>(file), {});
  };
  check(device.beginUpdate(1), "start a new update search");
  const auto search = device.next(205, utc);
  check(device.receive(envelope("update.offer", fixture("network-update-offer.json"), requestId(search)), 206) &&
        device.networkUpdate().state() == NetworkUpdateState::offered && !device.next(305, utc).length,
        "a matched offer does not authorize fetching any bytes");
  check(device.acceptUpdate(device.networkUpdate().offer()), "local approval starts block transfer");
  const auto block = device.next(305, utc);
  check(std::string_view(block.text.data(), block.length).find("update.chunk") != std::string_view::npos,
        "request the first block with the offered id");
  check(device.receive(envelope("update.chunk", fixture("network-update-chunk.json"), requestId(block)), 306) &&
        device.networkUpdate().state() == NetworkUpdateState::ready, "receive the complete package");
  check(device.takeUpdate().size() == updateHeaderSize + 352, "hand off the verified-length package");

  check(device.action("demo.ping") && !device.action("demo.ping"), "one pending action");
  auto action = device.next(307, utc);
  check(device.receive(envelope("action.started", R"({"id":"demo.ping"})", requestId(action)), 308) &&
        device.actionState() == ActionState::running, "correlate started");
  check(device.receive(envelope("action.completed", R"({"id":"demo.ping","message":"Done"})", requestId(action)), 309) &&
        device.actionState() == ActionState::completed, "correlate completion");
  auto hb = device.next(9005, utc);
  check(device.receive(envelope("heartbeat", "{}", requestId(hb)), 9010), "heartbeat response");
  check(device.action("demo.ping"), "can queue a new explicit action");
  device.disconnected();
  check(device.actionState() == ActionState::interrupted && !device.readings().online && profile.id() == "desk",
        "retains profile and clears pending action on disconnect");
  check(device.readings().stale && device.readings().metrics[0] == 43 && device.readings().metrics[4] == 128.5 &&
        std::string_view(device.readings().updatedAt.data()) == "29.11 12:00",
        "retain the last sample and its timestamp on disconnect");
  check(!device.launcher(LauncherSection::applications, 0), "clear launchers on disconnect");
  device.connected(10000);
  check(device.receive(hello, 10001), "hello after reconnect");
  auto auth = device.next(10002, utc);
  check(std::string_view(auth.text.data(), auth.length).find("\"type\":\"auth\"") != std::string_view::npos, "reuse issued token");
  check(device.receive(envelope("auth", R"({"role":"device"})", requestId(auth)), 10003) &&
        device.receive(envelope("profile.snapshot", "{\"profile\":" + json + ",\"revision\":1}"), 10004) &&
        device.readings().stale && device.actionState() == ActionState::interrupted && !device.next(10005, utc).length,
        "a new profile does not freshen the old sample or replay the interrupted action");
  auto telemetry = envelope("telemetry.snapshot", R"({"mode":"mock","metrics":{"cpu.percent":{"status":"ok","value":43.2},"cpu.frequency.mhz":{"status":"ok","value":1200.5}}})");
  telemetry.replace(telemetry.find("2026-11-29T12:00:00Z"), 20, "2026-11-29T12:01:35.123Z");
  check(device.receive(telemetry, 10006) && !device.readings().stale && !device.readings().metrics[4] &&
        device.readings().logicalCPUCount == 0 && !device.readings().metrics[static_cast<size_t>(MetricKey::cpuFrequency) - 1] &&
        std::string_view(device.readings().updatedAt.data()) == "29.11 12:01", "new sample updates time and clears omitted metrics");
  const auto month = telemetry.find("2026-11-29");
  telemetry.replace(month, 10, "2026-02-30");
  check(!device.receive(telemetry, 10007) && std::string_view(device.readings().updatedAt.data()) == "29.11 12:01",
        "invalid timestamps preserve the last valid sample");
  device.connected(11000);
  check(device.receive(hello, 11001), "hello before revocation");
  auth = device.next(11002, utc);
  check(!device.receive(envelope("error", R"({"code":"auth_failed","message":"revoked"})", requestId(auth)), 11003) &&
        !device.canConnect() && device.link() == DeviceLink::needsPairing && !device.readings().metrics[0] &&
        !device.readings().updatedAt[0] && !device.readings().stale, "revocation clears the previous session's readings");
  std::cout << "Device session pairing, snapshot, telemetry, heartbeat, action and reconnection passed\n";
}
