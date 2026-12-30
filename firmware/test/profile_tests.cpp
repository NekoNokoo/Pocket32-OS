#include <pocket32/profile.hpp>
#include <pocket32/profile_font.hpp>
#include <pocket32/profile_screen.hpp>
#include <pocket32/keyboard.hpp>
#include <pocket32/bridge_setup.hpp>
#include <pocket32/shell.hpp>


#include <array>
#include <charconv>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <iterator>
#include <string>

#include <yyjson.h>

using namespace pocket;

void check(bool ok, std::string_view description) {
  if (ok) return;
  std::cerr << description << '\n';
  std::exit(1);
}

std::string read(const std::filesystem::path& path) {
  std::ifstream file(path, std::ios::binary);
  check(bool(file), "open shared fixture");
  return {std::istreambuf_iterator<char>(file), {}};
}

std::string changed(std::string text, std::string_view before, std::string_view after) {
  const auto pos = text.find(before);
  check(pos != text.npos, "fixture mutation must match");
  text.replace(pos, before.size(), after);
  return text;
}

void writeSnapshot(const std::filesystem::path& input, const std::filesystem::path& output, size_t page) {
  Profile profile;
  check(profile.load(read(input)) == ProfileError::none, "load snapshot profile");
  MonoFrame frame;
  std::array<uint8_t, maxImageBytes> scratch;
  ScreenReadings sample;
  History history{};
  MediaReading media;
  if (const char* mode = std::getenv("POCKET32_FIXTURE")) {
    sample.localTime = "09:55";
    sample.weekday = 2;
    sample.day = 29;
    sample.month = 12;
    sample.battery = {85, false};
    sample.online = sample.wifi = true;
    sample.metrics = {32, 56, 76,   48, 32, 18, 14, 512,  128, 45,   9,  38, 7,  1,  152,
                      1,  88, 4600, 54, 49, 68, 72, 2320, 124, 1450, 45, 44, 85, 42, 75};
    for (size_t i = 0; i < history.size(); ++i)
      for (size_t j = 0; j < 32; ++j) history[i][j] = float((i * 17 + j * 7 + j * j % 17) % 76 + 12);
    sample.history = &history;
    if (std::string_view(mode) == "zero") sample.metrics.fill(0);
    if (std::string_view(mode) == "max") sample.metrics.fill(100);
    if (std::string_view(mode) == "long") {
      std::snprintf(
          media.title.data(), media.title.size(),
          "Очень длинное название музыкальной композиции, которое должно аккуратно сокращаться по ширине карточки");
      std::snprintf(media.artist.data(), media.artist.size(), "Демонстрационная запись");
      std::snprintf(media.source.data(), media.source.size(), "Тестовый источник");
      media.position = 125;
      media.duration = 218;
      media.playing = true;
      media.coverId[0] = '1';
      for (size_t i = 0; i < media.cover.size(); ++i) media.cover[i] = (i / 16 + i % 16 * 8) % 24 < 12 ? 255 : 0;
      sample.media = &media;
    }
  }
  check(renderProfile(frame, profile, page, sample, scratch.data(), scratch.size(), true), "render snapshot frame");
  const auto orientation = profile.orientation();
  const int width = logicalWidth(orientation);
  const int height = logicalHeight(orientation);
  std::ofstream file(output, std::ios::binary);
  check(bool(file), "open snapshot output");
  file << "P4\n" << width << ' ' << height << '\n';
  std::array<uint8_t, MonoFrame::stride> row{};
  for (int y = 0; y < height; ++y) {
    row.fill(0);
    for (int x = 0; x < width; ++x) {
      const auto native = toNative({x, y}, orientation);
      if (frame.bytes()[size_t(native.y) * MonoFrame::stride + native.x / 8] & (0x80 >> (native.x % 8))) {
        row[x / 8] |= uint8_t(0x80 >> (x % 8));
      }
    }
    file.write(reinterpret_cast<const char*>(row.data()), width / 8);
  }
  file.close();
  check(bool(file), "write snapshot output");
}

int main(int argc, char** argv) {
  std::string pack;
  if (auto path = std::getenv("POCKET32_LANGUAGE")) {
    pack = read(path);
    check(language.load(pack.data(), pack.size()), "load reader language");
  }
  if ((argc == 4 || argc == 5) && std::string_view(argv[1]) == "--snapshot") {
    size_t page = 0;
    if (argc == 5) {
      const std::string_view input = argv[4];
      const auto end = input.data() + input.size();
      const auto parsed = std::from_chars(input.data(), end, page);
      check(parsed.ec == std::errc{} && parsed.ptr == end, "invalid snapshot page index");
    }
    writeSnapshot(argv[2], argv[3], page);
    return 0;
  }
  check(argc == 2, "protocol fixture directory");
  const std::filesystem::path protocol = argv[1];
  const auto setup = read(protocol / "testdata/device-sd-setup.json");
  NetworkSettings bootstrap;
  check(parseBridgeSetup(setup, bootstrap) && std::string_view(bootstrap.host) == "192.0.2.20" &&
        bootstrap.port == 47323 && bootstrap.ip[3] == 20 && bootstrap.pin[0] == 0x01 &&
        bootstrap.pin[31] == 0xef && bootstrap.ssid[0] == '\0' && bootstrap.password[0] == '\0',
        "read public Bridge configuration from microSD");
  check(!parseBridgeSetup(changed(setup, "\"v\":1", "\"v\":2"), bootstrap), "reject unknown setup version");
  check(!parseBridgeSetup(changed(setup, "\"v\":1", "\"v\":1,\"code\":\"012345abcdef\""), bootstrap), "reject pairing code in setup file");
  check(!parseBridgeSetup(changed(setup, "192.0.2.20", "224.0.0.1"), bootstrap), "reject non-unicast setup host");
  check(canImportBridgeSetup(true, false, false, {}), "start or retry card setup before pairing");
  check(!canImportBridgeSetup(true, false, false, "paired-token"), "protect a paired connection");
  check(!canImportBridgeSetup(true, true, false, {}), "protect saved credentials");
  check(!canImportBridgeSetup(true, false, true, {}), "wait for the vault operation");
  check(!canImportBridgeSetup(false, false, false, {}), "require a mounted card");
  check(parseRtcUtcInput("202402290915") == decodeBm8563(0, {0, 0x15, 0x09, 0x29, 0, 0x02, 0x24}), "parse leap day UTC");
  check(!parseRtcUtcInput("202302290915") && !parseRtcUtcInput("202412012460") && !parseRtcUtcInput("20241201123") &&
        !parseRtcUtcInput("202412019915") && !parseRtcUtcInput("202412010099") && !parseRtcUtcInput("202492011215"),
        "reject invalid calendar and time input");
  const RtcInputTime setupClock{firstRtcEpoch, 0xfffffff0};
  check(setupClock.at(0x000007c0) == firstRtcEpoch + 2, "carry setup time across the millis counter rollover");
  check(setupClock.at(0xfffffff0) == firstRtcEpoch, "keep UTC unchanged when no wizard time elapsed");
  check(!RtcInputTime{endRtcEpoch - 1, 0}.at(1000), "reject an expired RTC range before applying the wizard");
  Profile modern;
  check(modern.load(read(protocol / "testdata/dictello.json")) == ProfileError::none, "v3 profile");
  constexpr std::string_view controls[]{"media.previous",    "media.play_pause", "media.next",
                                        "media.volume_down", "media.mute",       "media.volume_up"};
  for (int x = 10; x < 470; ++x) check(modern.tap(0, {x, 630}).action == controls[(x - 10) * 6 / 460], "player zone");
  check(modern.tap(0, {240, 580}).action.empty(), "outside controls");
  {
    Profile dashboard;
    const auto json = changed(read(protocol / "testdata/dictello.json"), "cpu.temperature.celsius", "cpu.percent");
    check(dashboard.load(changed(json, "110", "100")) == ProfileError::none, "0–100 dial");
    MediaReading song;
    song.playing = true;
    song.duration = 300;
    song.coverId[0] = 'A';
    song.cover.fill(0xaa);
    ScreenReadings input;
    input.online = true;
    input.media = &song;
    MonoFrame actual, expected;
    for (int value = 0; value <= 100; ++value) {
      input.now = uint32_t(value * 1000);
      input.metrics[0] = value;
      song.position = value;
      input.incremental = value > 0;
      check(renderProfile(actual, dashboard, 0, input), "incremental v3 frame");
      input.incremental = false;
      check(renderProfile(expected, dashboard, 0, input) && actual.changedRegion(expected).empty(),
            "incremental and clean render agree");
    }
    input.incremental = true;
    input.media = nullptr;
    check(renderProfile(actual, dashboard, 0, input), "clear missing cover");
    input.incremental = false;
    check(renderProfile(expected,dashboard,0,input)&&actual.changedRegion(expected).empty(),"cover removed on idle");
  }
  auto defaultProfile = read(protocol / "default-profile.json");
  auto images = read(protocol / "testdata/image-profile.json");
  auto grouped = read(protocol / "testdata/grouped-profile.json");
  auto expanded = read(protocol / "testdata/expanded-widgets-profile.json");
  Profile profile;
  check(!profile.page(0) && profile.pageCount() == 0 && profile.button(0, Button::home, Gesture::shortPress).action.empty(),
        "an unloaded profile is inert");
  check(profile.load(defaultProfile) == ProfileError::none, "read default shared profile");
  check(profile.id() == "desk" && profile.pageCount() == 2 && profile.refreshMs() == 1000, "default metadata");
  check(profile.pageIndex(profile.page(1)->id) == 1 && !profile.pageIndex("missing"),
        "look up the previously selected page by stable ID after reconnecting");
  check(profile.page(0)->widgetCount == 6 && profile.widget(0, 0)->kind == WidgetKind::text, "typed widget view");
  check(!profile.page(2) && !profile.widget(1, 2), "bounds-safe access");

  auto next = profile.button(0, Button::right, Gesture::shortPress);
  check(next.page == 1 && next.action.empty(), "right advances");
  check(profile.button(1, Button::right, Gesture::shortPress).page == 0, "right wraps");
  check(profile.button(0, Button::left, Gesture::shortPress).page == 1, "left wraps");
  check(profile.button(1, Button::home, Gesture::shortPress).page == 0, "home opens the first page");
  check(profile.button(0, Button::right, Gesture::longPress).action == "demo.ping", "long press yields an action ID");
  check(profile.button(0, Button::power, Gesture::shortPress).action.empty(), "power is reserved");
  check(profile.tap(0, {35, 595}).page == 1, "page tile hit");
  check(profile.tap(0, {35, 505}).action == "demo.ping", "action tile hit");
  check(profile.tap(0, {0, 0}).action.empty(), "blank tap is inert");

  check(profile.load(expanded) == ProfileError::none, "read expanded widgets");
  check(profile.widget(0, 3)->kind == WidgetKind::gauge &&
        profile.widget(0, 3)->metric == MetricKey::gpu, "GPU gauge in shared fixture");
  check(profile.widget(0, 4)->metric == MetricKey::vram, "dedicated GPU memory in shared fixture");
  const auto ramProfile = changed(expanded, R"("source": "gpu.vram.percent")", R"("source": "ram.total.gib")");
  check(profile.load(ramProfile) == ProfileError::none, "read RAM volume in a numeric widget");
  check(profile.load(changed(ramProfile, R"("kind": "metric")", R"("kind": "gauge")")) == ProfileError::reference,
        "reject a RAM volume in a percentage gauge");
  const auto diskProfile = changed(expanded, R"("source": "gpu.vram.percent")", R"("source": "disk.system.free.gib")");
  check(profile.load(diskProfile) == ProfileError::none, "read disk space in a numeric widget");
  check(profile.load(changed(diskProfile, R"("kind": "metric")", R"("kind": "progress")")) == ProfileError::reference,
        "reject disk space in a percentage progress widget");
  const auto throughputProfile = changed(expanded, R"("source": "gpu.vram.percent")", R"("source": "disk.system.read.mibps")");
  check(profile.load(throughputProfile) == ProfileError::none, "read disk throughput in a numeric widget");
  check(profile.load(changed(throughputProfile, R"("kind": "metric")", R"("kind": "gauge")")) == ProfileError::reference,
        "reject throughput in a percentage gauge");
  const auto networkProfile = changed(expanded, R"("source": "gpu.vram.percent")", R"("source": "network.link")");
  check(profile.load(networkProfile) == ProfileError::none, "read the network link in a numeric widget");
  check(profile.load(changed(networkProfile, R"("kind": "metric")", R"("kind": "gauge")")) == ProfileError::reference,
        "reject the network link in a percentage gauge");
  const auto systemProfile = changed(expanded, R"("source": "gpu.vram.percent")", R"("source": "system.uptime.min")");
  check(profile.load(systemProfile) == ProfileError::none, "read system uptime in a numeric widget");
  check(profile.load(changed(systemProfile, R"("kind": "metric")", R"("kind": "progress")")) == ProfileError::reference,
        "reject system uptime in a percentage progress widget");
  const auto cpuProfile = changed(expanded, R"("source": "gpu.vram.percent")", R"("source": "cpu.logical.1.0.percent")");
  check(profile.load(cpuProfile) == ProfileError::none, "read a logical CPU metric source");
  check(profile.widget(0, 4)->cpu == LogicalCPU{1, 0}, "keep both parts of the CPU identifier");
  check(profile.load(changed(cpuProfile, "cpu.logical.1.0.percent", "cpu.logical.01.0.percent")) == ProfileError::reference,
        "reject noncanonical logical CPU keys");
  const auto frequencyProfile = changed(expanded, R"("source": "gpu.vram.percent")", R"("source": "cpu.frequency.mhz")");
  check(profile.load(frequencyProfile) == ProfileError::none, "read CPU frequency in a metric widget");
  check(profile.load(changed(frequencyProfile, R"("kind": "metric")", R"("kind": "progress")")) == ProfileError::reference,
        "reject CPU frequency in a percentage widget");
  check(profile.load(expanded) == ProfileError::none, "restore expanded widgets");
  MonoFrame offline;
  MonoFrame connected;
  check(renderProfile(offline, profile, 0, {}), "render new widgets offline");
  MonoFrame sleepPortrait;
  MonoFrame sleepLandscape;
  renderSleepScreen(sleepPortrait, Orientation::portrait);
  renderSleepScreen(sleepLandscape, Orientation::landscape);
  check(!sleepPortrait.changedRegion(MonoFrame{}).empty() && !sleepLandscape.changedRegion(MonoFrame{}).empty() &&
        !sleepPortrait.changedRegion(sleepLandscape).empty(),
        "sleep message is visible in both orientations");
  check(profile.load(defaultProfile) == ProfileError::none && !profile.overridesHomePress() &&
        profileHomeButton(profile, 0) == shellHomeButton(profile.orientation()), "default dashboard offers system Home");
  auto customized = changed(defaultProfile, R"("home.short": { "kind": "home" })",
                            R"("home.short": { "kind": "action", "target": "demo.ping" })");
  customized = changed(customized, R"("y": 98)", R"("y": 0)");
  check(profile.load(customized) == ProfileError::none && profile.overridesHomePress() &&
        profileHomeButton(profile, 0).empty(), "preserve custom Home actions and overlapping dashboard widgets");
  check(profile.load(defaultProfile) == ProfileError::none, "restore default");
  for (const auto orientation : {Orientation::portrait, Orientation::landscape}) {
    const auto layout = settingsLayout(orientation);
    check(settingsTap(orientation, {layout.eink.x + 1, layout.eink.y + 1}) == SettingsHit::eink,
          "E-Ink settings reachable without a network");
    check(settingsTap(orientation, {layout.power.x + 1, layout.power.y + 1}) == SettingsHit::power, "sleep settings reachable");
    PowerSettings idle;
    const auto timer = powerLayout(orientation);
    powerTap(idle, orientation, {timer.preset.x+1, timer.preset.y+1});
    check(idle.minutes == 10, "next timeout");
    powerTap(idle, orientation, {timer.more.x+1, timer.more.y+1});
    check(idle.minutes == 11, "custom timeout");
    powerTap(idle, orientation, {timer.online.x+1, timer.online.y+1});
    check(!idle.keepOnline, "toggle online hold");
    EinkSettings draft;
    check(einkTap(draft, orientation, {layout.mode.x + 1, layout.mode.y + 1}) == EinkHit::adjust &&
          draft.mode == 1 && draft.fullAfter == 60, "cycle from quality to balance");
    einkTap(draft, orientation, {layout.brightness.more.x + 1, layout.brightness.more.y + 1});
    check(draft.mode == 3 && draft.fullAfter == 61, "editing count selects custom");
    check(einkTap(draft, orientation, {layout.clear.x + 1, layout.clear.y + 1}) == EinkHit::clear,
          "manual refresh reachable in both orientations");
    const Point warmth{layout.warmth.more.x + 1, layout.warmth.more.y + 1};
    check(settingsTap(orientation, warmth) == SettingsHit::warmthUp &&
          settingsTap(orientation, {0, 0}) == SettingsHit::none,
          "settings hit test follows the rendered layout");
    check(settingsTap(orientation, {layout.home.x + 1, layout.home.y + 1}) == SettingsHit::home,
          "quick settings always provide a path to system Home");
    ShellNavigation shell;
    MonoFrame menu;
    renderShell(menu, orientation, shell, {});
    check(!menu.changedRegion(MonoFrame{}).empty(), "render Stock Home in both orientations");
    shell.open(ShellScreen::recovery);
    const auto actions = recoveryReadings();
    renderShell(menu, orientation, shell, actions);
    for (const auto& [secondary, action] :
         {std::pair{false, RecoveryAction::dashboards}, std::pair{true, RecoveryAction::restart}}) {
      const auto box = shellActionButton(orientation, true, secondary);
      const Point center{box.x + box.width / 2, box.y + box.height / 2};
      check(recoveryTap(orientation, center) == action, "recovery actions align with the rendered controls");
      const auto border = toNative({box.x, box.y}, orientation);
      check((menu.bytes()[border.y * (panelWidth / 8) + border.x / 8] & (0x80 >> (border.x % 8))) != 0,
            "recovery action is drawn on the display");
    }
    const auto home = shellHomeButton(orientation);
    check(recoveryTap(orientation, {home.x + 1, home.y + 1}) == RecoveryAction::none,
          "the recovery root has no Home touch target");
    const Point wifi{layout.wifi.x + 1, layout.wifi.y + 1};
    const Point address{layout.address.x + 1, layout.address.y + 1};
    check(settingsTap(orientation, wifi) == SettingsHit::none &&
          settingsTap(orientation, wifi, true) == SettingsHit::wifi &&
          settingsTap(orientation, address, true) == SettingsHit::address,
          "network editors are reachable only after trust provisioning");
    MonoFrame settingsFrame;
    MonoFrame changedSettings;
    QuickSettings settings;
    renderQuickSettings(settingsFrame, orientation, settings, {});
    settings.adjust(LightChannel::brightness, 1);
    renderQuickSettings(changedSettings, orientation, settings, {uint8_t(73), true});
    check(!settingsFrame.changedRegion(changedSettings).empty(), "light and battery values change the rendered screen");
    renderQuickSettings(settingsFrame, orientation, settings, {}, false, &draft);
    einkTap(draft, orientation, {layout.warmth.more.x + 1, layout.warmth.more.y + 1});
    renderQuickSettings(changedSettings, orientation, settings, {}, false, &draft);
    const auto valueChange = changedSettings.changedRegion(settingsFrame);
    check(draft.intervalMs == 1000 && !valueChange.empty() && valueChange.width * valueChange.height <= 48000,
          "changing interval updates a small native region");
    for (int i = 0; i < 65; ++i) einkTap(draft, orientation, {layout.warmth.more.x + 1, layout.warmth.more.y + 1});
    check(draft.intervalMs == 60000 && draft.valid(), "reader interval saturates at one minute");
    for (int i = 0; i < 65; ++i) einkTap(draft, orientation, {layout.warmth.less.x + 1, layout.warmth.less.y + 1});
    check(draft.intervalMs == 0 && draft.valid(), "reader restores profile interval");
    for (const auto page : {KeyboardPage::english, KeyboardPage::russian, KeyboardPage::digits,
                            KeyboardPage::symbols, KeyboardPage::hex}) {
      keyboardKeys(orientation, page, [&](Rect box, Key expected) {
        const auto tapped = keyboardTap(orientation, page, {box.x + box.width / 2, box.y + box.height / 2});
        check(tapped.action == expected.action && tapped.character == expected.character, "keyboard touch geometry");
        check(box.width >= 36 && box.height >= 48, "keyboard controls meet minimum touch size");
      });
    }
    Keyboard firstCode(KeyboardMode::pairing), secondCode(KeyboardMode::pairing);
    firstCode.press({KeyAction::character, U'a'});
    secondCode.press({KeyAction::character, U'7'});
    renderKeyboard(settingsFrame, orientation, firstCode);
    renderKeyboard(changedSettings, orientation, secondCode);
    check(settingsFrame.changedRegion(changedSettings).empty(), "different codes render the same masked field");
  }
  check(profile.load(expanded) == ProfileError::none, "restore expanded widgets for live telemetry");
  ScreenReadings live{};
  live.metrics[2] = 73;
  live.localTime = "12:34";
  live.online = true;
  check(renderProfile(connected, profile, 0, live) && !connected.changedRegion(offline).empty(),
        "actual inputs paint clock, status and GPU readings");
  auto powered = live;
  powered.battery = {73, false};
  check(renderProfile(offline, profile, 0, powered) && !connected.changedRegion(offline).empty(),
        "reader battery appears in profile");
  powered.battery.charging = true;
  check(renderProfile(connected, profile, 0, powered) && !connected.changedRegion(offline).empty(),
        "charging indicator changes even at the same percentage");
  check(renderProfile(connected, profile, 0, live), "restore dashboard without gauge");
  live.metrics[3] = 29;
  check(renderProfile(offline, profile, 0, live), "render the VRAM metric");
  const auto vramChange = connected.changedRegion(offline);
  const auto vramWidget = profile.widget(0, 4)->rect;
  const auto topLeft = toNative({vramWidget.x + vramWidget.width - 1, vramWidget.y}, profile.orientation());
  const auto bottomRight = toNative({vramWidget.x, vramWidget.y + vramWidget.height - 1}, profile.orientation());
  check(!vramChange.empty() && vramChange.x >= topLeft.x / 8 * 8 && vramChange.y >= topLeft.y &&
            vramChange.x + vramChange.width <= (bottomRight.x / 8 + 1) * 8 &&
            vramChange.y + vramChange.height <= bottomRight.y + 1,
        "VRAM changes only its own widget");
  check(profile.load(ramProfile) == ProfileError::none && renderProfile(offline, profile, 0, live),
        "render the RAM volume widget without a sample");
  live.metrics[4] = 128.5;
  check(renderProfile(connected, profile, 0, live) && !connected.changedRegion(offline).empty(),
        "render a fractional RAM volume over 100 GiB");
  check(profile.load(diskProfile) == ProfileError::none && renderProfile(offline, profile, 0, live),
        "render the disk widget without a sample");
  live.metrics[static_cast<size_t>(MetricKey::diskFree) - 1] = 640.5;
  check(renderProfile(connected, profile, 0, live) && !connected.changedRegion(offline).empty(),
        "render the measured free space in the disk widget");
  check(profile.load(throughputProfile) == ProfileError::none && renderProfile(offline, profile, 0, live),
        "render the throughput widget without a sample");
  live.metrics[static_cast<size_t>(MetricKey::diskRead) - 1] = 120.5;
  check(renderProfile(connected, profile, 0, live) && !connected.changedRegion(offline).empty(),
        "render measured throughput over 100 MiB per second");
  check(profile.load(networkProfile) == ProfileError::none, "load network profile to render link state");
  live.metrics[static_cast<size_t>(MetricKey::networkLink) - 1] = 0;
  check(renderProfile(offline, profile, 0, live), "render a disconnected network link");
  live.metrics[static_cast<size_t>(MetricKey::networkLink) - 1] = 1;
  check(renderProfile(connected, profile, 0, live) && !connected.changedRegion(offline).empty(),
        "render a distinct connected network link");
  check(profile.load(expanded) == ProfileError::none && renderProfile(offline, profile, 1, live),
        "render the system page without a sample");
  live.metrics[static_cast<size_t>(MetricKey::systemUptime) - 1] = 3067;
  live.metrics[static_cast<size_t>(MetricKey::systemPower) - 1] = 2;
  live.metrics[static_cast<size_t>(MetricKey::systemBattery) - 1] = 73;
  check(renderProfile(connected, profile, 1, live) && !connected.changedRegion(offline).empty(),
        "render uptime, charging and a battery progress reading");
  const std::string compactProgress = R"({"version":1,"id":"charge","title":"Charge","orientation":"portrait","refreshMs":250,
    "pages":[{"id":"power","title":"Power","widgets":[
    {"id":"battery","kind":"progress","label":"Charge","source":"system.battery.percent","x":32,"y":120,"w":90,"h":40}]}]})";
  for (const auto& layout : {compactProgress, changed(compactProgress, R"("w":90,"h":40)", R"("w":48,"h":88)")}) {
    check(profile.load(layout) == ProfileError::none && renderProfile(offline, profile, 0, live) &&
          profile.load(changed(layout, R"("kind":"progress")", R"("kind":"metric")")) == ProfileError::none &&
          renderProfile(connected, profile, 0, live), "render compact progress and numeric readings");
    const Rect box = profile.widget(0, 0)->rect;
    bool hasReading = false;
    for (int y = box.y + box.height / 2; y < box.y + box.height - 2; ++y) {
      for (int x = box.x + 2; x < box.x + box.width - 2; ++x) {
        const auto native = toNative({x, y}, profile.orientation());
        const auto offset = size_t(native.y) * MonoFrame::stride + native.x / 8;
        const auto bit = 0x80 >> (native.x % 8);
        check((offline.bytes()[offset] & bit) == (connected.bytes()[offset] & bit),
              "compact progress renders the same percentage as a numeric reading");
        hasReading |= (offline.bytes()[offset] & bit) != 0;
      }
    }
    check(hasReading, "a compact progress widget paints the percentage reading");
  }
  check(profile.load(cpuProfile) == ProfileError::none && renderProfile(offline, profile, 0, live),
        "draw a CPU widget with no matching sample");
  const LogicalCPUReading cpus[]{{{0, 0}, 3}, {{1, 0}, 57}};
  live.logicalCPUs = cpus;
  live.logicalCPUCount = 1;
  check(renderProfile(connected, profile, 0, live) && connected.changedRegion(offline).empty(),
        "another processor cannot change the widget");
  live.logicalCPUCount = 2;
  check(renderProfile(connected, profile, 0, live) && !connected.changedRegion(offline).empty(),
        "draw the matching processor reading");
  check(profile.load(frequencyProfile) == ProfileError::none && renderProfile(offline, profile, 0, live),
        "draw an unavailable CPU frequency");
  live.metrics[static_cast<size_t>(MetricKey::cpuFrequency) - 1] = 4300;
  check(renderProfile(connected, profile, 0, live) && !connected.changedRegion(offline).empty(),
        "draw a frequency in the CPU widget");
  check(profile.load(R"({"version":1,"id":"compact","title":"Compact","orientation":"portrait","refreshMs":1000,
    "pages":[{"id":"disk","title":"Disk","widgets":[{"id":"free","kind":"metric","label":"Disk","x":32,"y":96,
    "w":128,"h":128,"source":"disk.system.free.gib"}]}]})") == ProfileError::none, "load narrow disk metric");
  ScreenReadings compact;
  auto& freeSpace = compact.metrics[static_cast<size_t>(MetricKey::diskFree) - 1];
  freeSpace = 1234.1;
  check(renderProfile(offline, profile, 0, compact), "render narrow disk metric");
  freeSpace = 1234.2;
  check(renderProfile(connected, profile, 0, compact) && !connected.changedRegion(offline).empty(),
        "show the fractional digit even when the large font does not fit");
  const auto fontProfile = read(protocol / "testdata/widget-font-profile.json");
  check(profile.load(fontProfile) == ProfileError::none && profile.widget(0, 0)->fontSize == 24,
        "read the shared profile with an explicit font size");
  check(renderProfile(offline, profile, 0, compact), "render explicit font size");
  check(profile.load(changed(fontProfile, R"("fontSize": 24)", R"("fontSize": 12)")) == ProfileError::none &&
        renderProfile(connected, profile, 0, compact) && !connected.changedRegion(offline).empty(),
        "font size changes the native frame without changing the widget rectangle");
  check(profile.load(R"({"version":2,"id":"overhang","title":"Text","orientation":"portrait","refreshMs":1000,
    "pages":[{"id":"desk","title":"Desk","widgets":[
    {"id":"caption","kind":"text","x":32,"y":98,"w":48,"h":40,"fontSize":19,"label":"j"}]}]})") == ProfileError::none &&
        renderProfile(offline, profile, 0, compact), "render a compact block with a negative glyph bearing");
  const auto& descender = *std::find_if(std::begin(profileFont::glyphs), std::end(profileFont::glyphs),
                                     [](const auto& glyph) { return glyph.rune == 'j'; });
  check(descender.left < 0 && descender.width <= 8, "fixture uses a one-byte glyph that extends left of the pen");
  const Rect caption = profile.widget(0, 0)->rect;
  const int baseline = caption.y + (caption.height - profileFont::ascent - profileFont::descent) / 2 + profileFont::ascent;
  for (int row = 0; row < descender.height; ++row) {
    for (int column = -1; column <= descender.width; ++column) {
      const auto native = toNative({caption.x + column, baseline + descender.top + row}, profile.orientation());
      const size_t offset = size_t(native.y) * MonoFrame::stride + native.x / 8;
      const bool painted = (offline.bytes()[offset] & (0x80 >> (native.x % 8))) != 0;
      const bool expected = column >= 0 && column < descender.width &&
          (profileFont::pixels[descender.offset + row] & (0x80 >> column));
      check(painted == expected, "fitted firmware text keeps the complete glyph inside the left edge");
    }
  }
  check(profile.load(defaultProfile) == ProfileError::none && renderProfile(offline, profile, 0, compact),
        "render the original CPU widget");
  const auto narrower = changed(defaultProfile, R"("source": "cpu.percent", "x": 32, "y": 194, "w": 200)",
      R"("source": "cpu.percent", "x": 32, "y": 194, "w": 96)");
  check(profile.load(narrower) == ProfileError::none && renderProfile(connected, profile, 0, compact),
        "render the resized CPU widget");
  const Point oldEdge = toNative({231, 260}, profile.orientation());
  const size_t edgeByte = size_t(oldEdge.y) * MonoFrame::stride + oldEdge.x / 8;
  const auto edgeBit = 0x80 >> (oldEdge.x % 8);
  const auto resizeArea = connected.changedRegion(offline);
  check((offline.bytes()[edgeByte] & edgeBit) && !(connected.bytes()[edgeByte] & edgeBit) &&
        oldEdge.x >= resizeArea.x && oldEdge.x < resizeArea.x + resizeArea.width &&
        oldEdge.y >= resizeArea.y && oldEdge.y < resizeArea.y + resizeArea.height,
        "a partial refresh clears the old border outside the resized widget");
  const std::string tallLabel = R"({"version":2,"id":"wrap","title":"Wrap","orientation":"portrait","refreshMs":1000,
    "pages":[{"id":"text","title":"Text","widgets":[
    {"id":"caption","kind":"text","x":32,"y":98,"w":96,"h":120,"fontSize":28,"label":"Тест связи"}]}]})";
  const auto laidOutRows = changed(tallLabel,
      R"({"id":"caption","kind":"text","x":32,"y":98,"w":96,"h":120,"fontSize":28,"label":"Тест связи"})",
      R"({"id":"top","kind":"text","x":32,"y":118,"w":96,"h":40,"fontSize":28,"label":"Тест"},
         {"id":"bottom","kind":"text","x":32,"y":158,"w":96,"h":40,"fontSize":28,"label":"связи"})");
  check(profile.load(tallLabel) == ProfileError::none && renderProfile(offline, profile, 0, compact) &&
        profile.load(laidOutRows) == ProfileError::none && renderProfile(connected, profile, 0, compact) &&
        connected.changedRegion(offline).empty(),
        "wrapping a tall label keeps both words at the requested size");
  const auto compactLabel = changed(tallLabel, R"("w":96,"h":120,"fontSize":28)", R"("w":72,"h":64,"fontSize":48)");
  auto compactRows = changed(laidOutRows, R"("y":118,"w":96,"h":40,"fontSize":28)", R"("y":94,"w":72,"h":40,"fontSize":22)");
  compactRows = changed(compactRows, R"("y":158,"w":96,"h":40,"fontSize":28)", R"("y":126,"w":72,"h":40,"fontSize":22)");
  check(profile.load(compactLabel) == ProfileError::none && renderProfile(offline, profile, 0, compact) &&
        profile.load(compactRows) == ProfileError::none && renderProfile(connected, profile, 0, compact) &&
        connected.changedRegion(offline).empty(),
        "wrap a large requested font into two readable rows after shrinking the widget");
  const std::string wrapped = R"({"version":2,"id":"wrap","title":"Wrap","orientation":"portrait","refreshMs":1000,
    "pages":[{"id":"text","title":"Text","widgets":[{"id":"caption","kind":"text","x":32,"y":98,
    "w":48,"h":96,"fontSize":10,"label":"Caption withaverylongword and AAAAAA"}]}]})";
  check(profile.load(wrapped) == ProfileError::none && renderProfile(offline, profile, 0, compact),
        "render wrapped text in a narrow widget");
  check(profile.load(changed(wrapped, "AAAAAA", "ZZZZZZ")) == ProfileError::none &&
        renderProfile(connected, profile, 0, compact) && !connected.changedRegion(offline).empty(),
        "preserve the end of the caption when the widget has room for several rows");
  const auto cropped = changed(wrapped, R"("h":96)", R"("h":40)");
  check(profile.load(cropped) == ProfileError::none && renderProfile(offline, profile, 0, compact) &&
        profile.load(changed(cropped, "AAAAAA", "ZZZZZZ")) == ProfileError::none &&
        renderProfile(connected, profile, 0, compact) && connected.changedRegion(offline).empty(),
        "crop the hidden end of the caption when the widget is too short");
  const std::string actionCaption = R"({"version":2,"id":"wrap","title":"Wrap","orientation":"portrait","refreshMs":1000,
    "pages":[{"id":"text","title":"Text","widgets":[
    {"id":"button","kind":"action","target":"demo.ping","x":32,"y":98,"w":84,"h":120,
    "fontSize":10,"label":"Запустить выбранный сценарий AAAAAA"}]}]})";
  ScreenReadings buttonOnline;
  buttonOnline.online = true;
  for (const auto& caption : {
      actionCaption, changed(actionCaption, R"("kind":"action","target":"demo.ping")", R"("kind":"page","target":"text")"),
  }) {
    check(profile.load(caption) == ProfileError::none && renderProfile(offline, profile, 0, buttonOnline) &&
          profile.load(changed(caption, "AAAAAA", "ZZZZZZ")) == ProfileError::none &&
          renderProfile(connected, profile, 0, buttonOnline) && !connected.changedRegion(offline).empty(),
          "preserve the end of the wrapped button caption");
  }
  const auto metricCaption = changed(
      changed(actionCaption, R"("kind":"action","target":"demo.ping")", R"("kind":"metric","source":"cpu.percent")"),
      R"("h":120)", R"("h":176)");
  auto metricReadings = live;
  metricReadings.metrics[0] = 57;
  check(profile.load(metricCaption) == ProfileError::none && renderProfile(offline, profile, 0, metricReadings) &&
        profile.load(changed(metricCaption, "AAAAAA", "ZZZZZZ")) == ProfileError::none &&
        renderProfile(connected, profile, 0, metricReadings) && !connected.changedRegion(offline).empty(),
        "preserve the end of the wrapped metric caption");
  const auto progressCaption = changed(
      changed(metricCaption, R"("kind":"metric")", R"("kind":"progress")"),
      "Запустить выбранный сценарий AAAAAA", "Загрузка GPU AAAAAA");
  const auto compactGaugeCaption = changed(
      changed(progressCaption, R"("kind":"progress")", R"("kind":"gauge")"), R"("w":84)", R"("w":108)");
  for (const auto& caption : {progressCaption, compactGaugeCaption}) {
    check(profile.load(caption) == ProfileError::none && renderProfile(offline, profile, 0, metricReadings) &&
          profile.load(changed(caption, "AAAAAA", "ZZZZZZ")) == ProfileError::none &&
          renderProfile(connected, profile, 0, metricReadings) && !connected.changedRegion(offline).empty(),
          "preserve the end of the caption in a compact gauge or progress bar");
  }
  const auto statusCaption = changed(
      changed(progressCaption, R"("kind":"progress","source":"cpu.percent")", R"("kind":"status")"),
      R"("orientation":"portrait")", R"("orientation":"landscape")");
  auto nextReadings = live;
  nextReadings.localTime = "12:35";
  nextReadings.online = false;
  for (const auto& caption : {statusCaption, changed(statusCaption, R"("kind":"status")", R"("kind":"clock")")}) {
    check(profile.load(caption) == ProfileError::none && renderProfile(offline, profile, 0, live) &&
          profile.load(changed(caption, "AAAAAA", "ZZZZZZ")) == ProfileError::none &&
          renderProfile(connected, profile, 0, live), "render the clock or connection caption");
    const auto captionChange = connected.changedRegion(offline);
    check(!captionChange.empty() && captionChange.y + captionChange.height <= 186,
          "keep the end of the caption above the clock or connection reading");
    check(profile.load(caption) == ProfileError::none && renderProfile(connected, profile, 0, nextReadings),
          "render a different clock or connection reading");
    const auto readingChange = connected.changedRegion(offline);
    check(!readingChange.empty() && readingChange.y >= 186 && readingChange.y < 274,
          "draw the new reading below the caption");
  }
  for (const auto& invalid : {
      changed(fontProfile, R"("version": 2)", R"("version": 1)"),
      changed(fontProfile, R"("fontSize": 24)", R"("fontSize": 9)"),
      changed(fontProfile, R"("fontSize": 24)", R"("fontSize": 65)"),
      changed(fontProfile, R"("fontSize": 24)", R"("fontSize": null)"),
      changed(fontProfile, R"("kind": "text")", R"("kind": "separator")"),
  }) check(profile.load(invalid) != ProfileError::none, "reject unsupported font field");
  check(profile.load(expanded) == ProfileError::none, "restore expanded widgets for stale telemetry");
  check(renderProfile(offline, profile, 1, live), "draw the profile with unavailable Radeon sensors");
  live.metrics[static_cast<size_t>(MetricKey::radeonHotSpot) - 1] = 80;
  live.metrics[static_cast<size_t>(MetricKey::radeonFan) - 1] = 0;
  check(renderProfile(connected, profile, 1, live) && !connected.changedRegion(offline).empty(),
        "draw Radeon Hot Spot temperature and zero-RPM fan readings");
  check(renderProfile(offline, profile, 1, live), "draw with unavailable storage temperatures");
  live.metrics[static_cast<size_t>(MetricKey::diskTemperature) - 1] = 51.2;
  live.metrics[static_cast<size_t>(MetricKey::systemDiskTemperature) - 1] = 39.3;
  check(renderProfile(connected, profile, 1, live) && !connected.changedRegion(offline).empty(),
        "draw the overall and system drive temperatures");
  ScreenReadings stale = live;
  stale.online = false;
  stale.stale = true;
  stale.sampleMock = true;
  stale.notice = "Ответ потерян";
  std::copy_n("29.11 12:00", 11, stale.updatedAt.begin());
  MonoFrame oldStamp;
  MonoFrame newStamp;
  check(renderProfile(oldStamp, profile, 0, stale), "retain measurements and render the stale footer");
  stale.updatedAt[10] = '1';
  check(renderProfile(newStamp, profile, 0, stale), "render a different last-update time");
  const auto footerChange = oldStamp.changedRegion(newStamp);
  check(!footerChange.empty() && footerChange.x >= panelWidth - 32,
        "the last-update time changes the visible footer in portrait");
  check(profile.load(grouped) == ProfileError::none, "read grouped profile");
  check(profile.widget(0, 0)->group == profile.widget(0, 2)->group, "group metadata retained");

  check(profile.load(images) == ProfileError::none, "read image profile");
  std::array<uint8_t, 4> bits{};
  const auto image = profile.image("demo.ping");
  check(image && image->width == 9 && image->height == 2 && image->bytes == bits.size(), "image metadata");
  check(!profile.decodeImage("demo.ping", bits.data(), bits.size() - 1), "reject short output buffer");
  check(profile.decodeImage("demo.ping", bits.data(), bits.size()), "decode packed bitmap");
  check(bits == std::array<uint8_t, 4>{0x80, 0x80, 0xff, 0x00}, "canonical bit order and row padding");

  MonoFrame frame;
  check(renderProfile(frame, profile, 0, {}, bits.data(), bits.size()), "render the shared image fixture");
  const auto black = [&](Point point) {
    const auto native = toNative(point, profile.orientation());
    return (frame.bytes()[native.y * MonoFrame::stride + native.x / 8] & (0x80 >> (native.x % 8))) != 0;
  };
  check(black({80, 100}) && !black({120, 100}), "native portrait preserves scaled black and white image pixels");
  const auto previous = frame;
  check(!renderProfile(frame, profile, 0, {}, bits.data(), 3) && frame.changedRegion(previous).empty(),
        "an insufficient scratch buffer leaves the rendered frame intact");
  const auto shortcuts = read(std::filesystem::path(argv[1]) / "testdata/shortcut-profile.json");
  check(profile.load(shortcuts) == ProfileError::none, "load action icons");
  check(profile.widget(0, 0)->icon == "arrows" && profile.widget(0, 0)->label.empty(), "keep icon-only action");
  check(profile.button(0, Button::right, Gesture::shortPress).action == "shortcut.arrows", "physical shortcut binding");
  check(profile.tap(0, {110, 140}).action == "shortcut.arrows", "icon-only action input");
  check(renderProfile(frame, profile, 0, {}, bits.data(), bits.size()), "render action icons offline");
  check(black({101, 137}) && !black({121, 137}), "offline action icon preserves raster");
  check(renderProfile(frame, profile, 0, live, bits.data(), bits.size()), "render action icons online");
  check(!black({101, 137}) && black({121, 137}), "online action icon inverts raster");
  check(profile.load(changed(shortcuts, R"("icon": "arrows")", R"("icon": "missing")")) == ProfileError::reference,
        "reject missing action icon");

  check(profile.load(defaultProfile) == ProfileError::none, "restore default fixture");
  check(renderProfile(frame, profile, 0, {}) && !frame.changedRegion(previous).empty(), "render the default profile");
  check(profile.swipe(0, {30, 100}, {200, 102}).page == 1 &&
        !profile.swipe(0, {30, 100}, {64, 200}).page, "navigate only on horizontal swipes");
  check(profile.load(images) == ProfileError::none, "restore the image fixture");

  const auto lastId = profile.id();
  check(profile.load(changed(images, "gID/AA==", "gIH/AA==")) == ProfileError::asset, "reject nonzero row padding");
  check(profile.load(changed(images, "gID/AA==", "gID/AB==")) == ProfileError::asset, "reject noncanonical base64");
  check(profile.load(changed(grouped, R"("group": "pair")", R"("group": "orphan")")) == ProfileError::reference,
        "reject a singleton group");

  const std::array invalid{
      changed(defaultProfile, "\"version\": 1", "\"version\": 4"),
      changed(defaultProfile, "\"id\": \"desk\"", "\"ID\": \"desk\""),
      changed(defaultProfile, "\"id\": \"desk\"", "\"id\": \"desk\", \"\\u0069d\": \"duplicate\""),
      changed(defaultProfile, "\"version\": 1", "\"version\": 1.0"),
      changed(defaultProfile, "\"x\": 32", "\"x\": 999"),
      changed(defaultProfile, "\"target\": \"controls\"", "\"target\": \"missing\""),
      changed(defaultProfile, "\"left.short\"", "\"power.short\""),
      changed(defaultProfile, "\"id\": \"cpu\"", "\"id\": \"heading\""),
      changed(defaultProfile, "\"title\":", "\"unexpected\": true, \"title\":"),
      changed(defaultProfile, "\"id\": \"desk\"", "\"id\": \"bad\\u0000id\""),
      changed(defaultProfile, "\"id\": \"desk\"", "\"id\": null"),
      changed(defaultProfile, R"("refreshMs": 1000)", R"("refreshMs": 18446744073709551615)"),
      defaultProfile + "{}",
      std::string(98 * 1024, ' '),
  };
  for (const auto& text : invalid) {
    check(profile.load(text) != ProfileError::none, "reject malformed or incompatible profile");
    check(profile.id() == lastId && profile.image("demo.ping").has_value(), "invalid profile preserves active state");
  }
  check(profile.load(R"({"version":1,"id":"empty","title":"Пусто","orientation":"landscape","refreshMs":1000,"pages":[{"id":"first","title":"Я","widgets":[]}]})")
        == ProfileError::none, "accept empty landscape page");
  check(profile.page(0)->widgetCount == 0 && profile.orientation() == Orientation::landscape, "empty page model");
  const std::string asset =
      R"("full":{"name":"Full screen","width":800,"height":480,"bits":")" +
      std::string(64000, 'A') + R"("})";
  const std::string cover =
      R"({"version":1,"id":"canvas","title":"Canvas","orientation":"landscape","refreshMs":1000,"pages":[{"id":"first","title":"First","widgets":[]}],"assets":{)";
  check(profile.load(cover + asset + "}}") == ProfileError::none &&
        profile.image("full")->bytes == maxImageBytes, "accept the full bitmap budget");
  check(profile.load(cover + asset + R"(,"tiny":{"name":"Tiny","width":1,"height":1,"bits":"AA=="}}})")
        == ProfileError::asset && profile.id() == "canvas", "reject the aggregate bitmap limit");
  alignas(std::max_align_t) std::array<uint8_t, 4096> memory{};
  yyjson_alc memoryPool{};
  check(yyjson_alc_pool_init(&memoryPool, memory.data(), memory.size()), "initialize bounded test allocator");
  Profile constrained(&memoryPool);
  check(constrained.load(cover + asset + "}}") == ProfileError::memory && constrained.pageCount() == 0,
        "allocator failure produces a clean load error");
  std::cout << "Shared profiles, strict rejection, packed images and navigation passed\n";
}
