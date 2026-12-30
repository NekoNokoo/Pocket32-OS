#include <pocket32/diagnostic.hpp>
#include <pocket32/trial.hpp>
#include <pocket32/wifi_trial.hpp>
#include <pocket32/graphics.hpp>
#include <pocket32/input.hpp>
#include <pocket32/power.hpp>
#include <pocket32/quick_settings.hpp>
#include <pocket32/eink_settings.hpp>
#include <pocket32/keyboard.hpp>
#include <pocket32/network_vault.hpp>
#include <pocket32/network_editor.hpp>
#include <pocket32/device_discovery.hpp>
#include <pocket32/recovery.hpp>
#include <pocket32/rtc.hpp>
#include <pocket32/network_vault.hpp>
#include <pocket32/host_slots.hpp>
#include <pocket32/shell.hpp>

#include <cstdlib>
#include <iostream>
#include <limits>
#include <string_view>

using namespace pocket;

void check(bool condition, std::string_view scenario) {
  if (!condition) {
    std::cerr << scenario << '\n';
    std::exit(1);
  }
}

void testCoordinates() {
  for (const auto orientation : {Orientation::landscape, Orientation::portrait}) {
    const auto width = logicalWidth(orientation);
    const auto height = logicalHeight(orientation);
    for (const auto logical : {Point{0, 0}, Point{width - 1, 0}, Point{0, height - 1}, Point{width - 1, height - 1}}) {
      const auto native = toNative(logical, orientation);
      check(native.x >= 0 && native.x < panelWidth && native.y >= 0 && native.y < panelHeight,
            "mapped corner must be inside the native panel");
      check(fromNative(native, orientation) == logical, "touch reverses the display transform");
    }
  }
  check(toNative({0, 0}, Orientation::portrait) == Point{0, 479}, "portrait rotation");
}

void testFramebuffer() {
  MonoFrame frame;
  MonoFrame previous;
  frame.fill({-3, 2, 6, 1}, Orientation::landscape);
  check(frame.bytes()[2 * 100] == 0xe0, "clips left and uses MSB-first black bits");
  frame.fill({1, 2, 1, 1}, Orientation::landscape, false);
  check(frame.bytes()[2 * 100] == 0xa0, "white erases a single bit");
  frame.fill({0, 0, 1, 1}, Orientation::portrait);
  check(frame.bytes()[479 * 100] == 0x80, "portrait writes into native stride");
  frame.fill({std::numeric_limits<int>::max(), 0, 2, 1}, Orientation::landscape);
  frame.fill({-1, 0, -1, 2}, Orientation::portrait);
  check(frame.changedRegion(previous) == Rect{0, 2, 8, 478}, "dirty area is byte-aligned");
  previous = frame;
  check(frame.changedRegion(previous).empty(), "identical frames do not refresh");
  frame.fill({799, 479, 100, 100}, Orientation::landscape);
  check(frame.bytes().back() == 1, "clips bottom and right");
  unsigned pixels = 0;
  check(frame.changedRegion(previous, &pixels) == Rect{792, 479, 8, 1} && pixels == 1, "rightmost byte diff");
}

void testBitmap() {
  MonoFrame frame;
  const uint8_t bits[] = {0x80, 0x80, 0x40, 0x00};
  check(frame.blit({-1, 1}, 9, 2, bits, sizeof(bits), Orientation::landscape), "valid padded image");
  check(frame.bytes()[100] == 0x01 && frame.bytes()[200] == 0x80, "bitmap clips without changing source stride");
  check(!frame.blit({0, 0}, 9, 2, bits, 3, Orientation::portrait), "rejects truncated bitmap");
  check(frame.blit({0, 0}, 9, 2, bits, sizeof(bits), Orientation::portrait), "portrait bitmap");
  check((frame.bytes()[47900] & 0x80) != 0 && (frame.bytes()[47100] & 0x80) != 0,
        "rotated bitmap retains both ends of padded row");
}

void testDiagnosticFrame() {
  MonoFrame idle;
  MonoFrame active;
  DiagnosticState state;
  renderDiagnostic(idle, state);
  check(idle.changedRegion(MonoFrame{}) == Rect{8, 10, 784, 460}, "portrait diagnostic fits native scan extent");
  state.trialStage = 4;
  renderDiagnostic(active, state);
  check(!active.changedRegion(idle).empty(), "show failed check without serial");
  state.returnArmed = true;
  state.backedUp = true;
  renderDiagnostic(active, state);
  check(!active.changedRegion(idle).empty(), "show verified return and backup");
  state = {};
  state.lastButton = Button::left;
  renderDiagnostic(active, state);
  const Rect marker = active.changedRegion(idle);
  check(!marker.empty() && marker.height == 10 && marker.width <= 16, "button updates only its indicator");
  state.lastNativeTouch = Point{100, 100};
  renderDiagnostic(active, state);
  check((active.bytes()[10000 + 100 / 8] & (0x80 >> (100 % 8))) != 0, "tap marker follows native coordinates");
  state.orientation = Orientation::landscape;
  renderDiagnostic(active, state);
  check((active.bytes()[10000 + 100 / 8] & (0x80 >> (100 % 8))) != 0, "same physical point in landscape");
}

void testEink() {
  check(EinkSettings{}.valid() && EinkSettings{1, 60, 1000}.valid() && EinkSettings{2, 300, 60000}.valid() &&
        EinkSettings{3, 35, 0}.valid(), "presets and custom settings");
  check(!EinkSettings{1, 12, 0}.valid() && !EinkSettings{2, 300, 999}.valid() && !EinkSettings{3, 301, 0}.valid() &&
        !EinkSettings{3, 11, 0}.valid() && !EinkSettings{4, 12, 0}.valid() && !EinkSettings{0, 12, 60001}.valid(),
        "reject unsafe or ambiguous settings");
  auto record = encodeEink({3, 99, 1500}, 42);
  const auto decoded = decodeEink(record);
  check(decoded && decoded->generation == 42 && decoded->settings.mode == 3 && decoded->settings.fullAfter == 99 &&
        decoded->settings.intervalMs == 1500, "SD record round trip");
  for (auto& byte : record) {
    byte ^= 1;
    check(!decodeEink(record), "reject damaged settings even when values are in range");
    byte ^= 1;
  }
  check(!decodeEink(encodeEink({3, 10, 0}, 7)), "reject invalid limit with intact checksum");
  RefreshPlanner planner(220, 300);
  const Rect dot{0, 0, 8, 1}, panel{0, 0, panelWidth, panelHeight};
  planner.presented(RefreshKind::full, 0);
  check(planner.next(panel, 220, false, true) == RefreshKind::fast, "large bounds avoid synchronous window");
  check(planner.next({0, 0, 800, 60}, 220, false, true) == RefreshKind::window &&
        planner.next({0, 0, 800, 61}, 220, false, true) == RefreshKind::fast &&
        planner.next({7, 0, 8, 1}, 220, false, true) == RefreshKind::fast &&
        planner.next({792, 479, 16, 1}, 220, false, true) == RefreshKind::fast, "SDK limits and byte alignment");
  for (unsigned i = 1; i <= 300; ++i) {
    check(planner.next(dot, i * 220, false, true) == RefreshKind::window, "allow small updates up to budget");
    planner.presented(RefreshKind::window, i * 220, 1);
  }
  check(planner.next({}, 70000, false, true) == RefreshKind::none &&
        planner.next(dot, 70000, false, true) == RefreshKind::full, "no idle cleanup");
  planner.presented(RefreshKind::full, 70000);
  for (int i = 1; i <= 12; ++i) planner.presented(RefreshKind::fast, 70000 + i * 220, panelWidth * panelHeight);
  check(planner.next(dot, 75000, false, true) == RefreshKind::full, "early cleanup after heavy changes");
  planner.presented(RefreshKind::full, 75000);
  check(planner.next({}, 75220, true, true) == RefreshKind::full, "manual clear overrides unchanged frame");
  for (int i = 1; i <= 12; ++i) planner.presented(RefreshKind::window, 75000 + i * 220, 1);
  planner.configure(1000, 12);
  check(planner.next(dot, 78000, false, true) == RefreshKind::none &&
        planner.next(dot, 79000, false, true) == RefreshKind::full, "mode change retains cadence and counter");
}

void testRefreshCadence() {
  RefreshPlanner refresh(250, 2);
  const Rect dirty{8, 10, 16, 15};
  check(refresh.next({}, 0, false, true) == RefreshKind::full, "first refresh is full");
  refresh.presented(RefreshKind::full, 0);
  check(refresh.next(dirty, 249, false, true) == RefreshKind::none, "updates are coalesced");
  check(refresh.next(dirty, 250, false, true) == RefreshKind::window, "supported panel uses the dirty window");
  refresh.presented(RefreshKind::window, 250);
  check(refresh.next(dirty, 500, false, false) == RefreshKind::fast, "uses full-frame fast waveform without window support");
  refresh.presented(RefreshKind::fast, 500);
  check(refresh.next({}, 750, false, true) == RefreshKind::none, "nothing changes while idle");
  check(refresh.next(dirty, 750, false, true) == RefreshKind::full, "periodic full refresh cleans ghosting");
  refresh.presented(RefreshKind::full, 750);
  check(refresh.next({}, 1000, true, true) == RefreshKind::full, "orientation invalidates previous image");
  refresh.presented(RefreshKind::full, std::numeric_limits<uint32_t>::max() - 199);
  check(refresh.next(dirty, 50, false, true) == RefreshKind::window, "refresh cadence survives clock wrap");
}

void testButtonGestures() {
  ButtonGestures button;
  button.update(true, 10);
  check(button.update(false, 30).first == Gesture::none, "defers short event during double window");
  check(button.update(false, 289).first == Gesture::none, "short is not early");
  check(button.update(false, 290).first == Gesture::shortPress, "short at deadline");
  check(button.update(false, 291).first == Gesture::none, "short does not repeat");

  button.update(true, 400);
  button.update(false, 420);
  button.update(true, 500);
  check(button.update(false, 550).first == Gesture::doublePress, "two short releases become one double");
  check(button.update(false, 700).first == Gesture::none, "double cancels pending short");

  button.update(true, 1000);
  button.update(false, 1010);
  button.update(true, 1100);
  const auto delayed = button.update(false, 1700);
  check(delayed.first == Gesture::shortPress && delayed.second == Gesture::longPress,
        "retains both events if polling was delayed");

  constexpr uint32_t wrap = std::numeric_limits<uint32_t>::max();
  button.update(true, wrap - 100);
  check(button.update(false, 399).first == Gesture::longPress, "duration handles wrapping millisecond ticks");

  button.update(true, 700);
  button.update(false, 800);
  button.discard(false);
  check(button.update(false, 1100).first == Gesture::none, "discard a pre-sleep pending short press");
  button.discard(true);
  check(button.update(true, 1200).first == Gesture::none && button.update(false, 1250).first == Gesture::none &&
        button.update(false, 1700).first == Gesture::none, "a held button's release after wake is not a new action");
}

void testPower() {
  PowerManager panel(0);
  PowerSettings cfg{};
  check(cfg.minutes == 5 && cfg.keepOnline && cfg.keepCharging && cfg.afterDisconnect, "panel defaults");
  panel.configure(cfg, 0);
  check(panel.update(650000, false, false, true, false) == PowerTransition::none, "Bridge keeps display on");
  panel.update(660000, false, false, false, false);
  check(panel.update(959999, false, false) == PowerTransition::none, "full interval on disconnect");
  check(panel.update(960000, false, false) == PowerTransition::sleep, "sleep after disconnect");
  PowerManager reconnected(0);
  reconnected.configure(cfg, 0);
  reconnected.update(100, false, false, true);
  reconnected.update(200, false, false);
  reconnected.update(300000, false, false, true);
  check(reconnected.update(300201, false, false, true) == PowerTransition::none, "reconnection cancels countdown");
  reconnected.update(310000, false, false, false, true);
  reconnected.update(610001, false, false);
  check(reconnected.update(910000, false, false) == PowerTransition::none &&
        reconnected.update(910001, false, false) == PowerTransition::sleep, "timer starts after final hold ends");
  PowerManager charger(0);
  charger.configure(cfg, 0);
  check(charger.update(400000, false, false, false, true) == PowerTransition::none, "charging holds sleep");
  charger.update(400100, true, false, true, true);
  check(charger.update(400200, false, false, true, true) == PowerTransition::sleep, "manual sleep overrides holds");
  PowerManager custom(0);
  cfg.minutes = 0;
  custom.configure(cfg, 0);
  check(custom.update(90000000, false, false) == PowerTransition::none, "never sleeps");
  cfg.minutes = 17;
  cfg.afterDisconnect = false;
  custom.configure(cfg, 0);
  custom.update(100, false, false, true);
  check(custom.update(2000000, false, false) == PowerTransition::none, "keep panel on after disconnect");
  cfg.keepOnline = cfg.keepCharging = false;
  custom.configure(cfg, 2000000);
  check(custom.update(3020000, false, false, true, true) == PowerTransition::sleep, "custom idle timer independent of holds");
  auto bytes = encodePower(cfg, 17);
  check(decodePower(bytes) && decodePower(bytes)->settings.minutes == 17 &&
        !decodePower(bytes)->settings.keepOnline, "power record round trip");
  bytes[4] ^= 1;
  check(!decodePower(bytes), "corruption rejected");
  PowerManager power(100, 3000);
  check(power.update(105, true, false) == PowerTransition::none, "press starts a gesture without sleeping");
  check(power.update(118, false, false) == PowerTransition::sleep && power.sleeping(), "short Power puts the device to sleep");
  check(power.update(160, false, true) == PowerTransition::none, "touch and other buttons do not wake the device");
  check(power.update(180, true, false) == PowerTransition::wake && !power.sleeping(), "Power wakes the device");
  check(power.update(300, false, false) == PowerTransition::none, "wake release does not send the device back to sleep");
  check(power.update(320, true, false) == PowerTransition::none &&
        power.update(920, false, false) == PowerTransition::settings, "long Power opens system settings without sleeping");
  check(power.update(3800, false, true) == PowerTransition::none, "active USB, action or input resets idle timer");
  check(power.update(6799, false, false) == PowerTransition::none &&
        power.update(6800, false, false) == PowerTransition::sleep, "sleep only when the idle period elapses");
  power.wake(6900);
  check(!power.sleeping() && power.update(6910, false, false) == PowerTransition::none &&
        power.update(6920, true, false) == PowerTransition::none &&
        power.update(6990, false, false) == PowerTransition::none,
        "an interrupt-based wake suppresses the debounced edge which may appear later");

  constexpr auto wrap = std::numeric_limits<uint32_t>::max();
  PowerManager timer(wrap - 100, 250);
  check(timer.update(148, false, false) == PowerTransition::none &&
        timer.update(149, false, false) == PowerTransition::sleep, "idle timer handles tick wrap");
}

void testQuickSettings() {
  QuickSettings settings;
  check(settings.brightness() == 0 && settings.warmth() == 50, "boot light is off with neutral temperature");
  check(!settings.adjust(LightChannel::brightness, -1), "light cannot go below zero");
  check(settings.adjust(LightChannel::brightness, 1) && settings.brightness() == 10, "brightness increases by ten");
  for (int i = 0; i < 9; ++i) settings.adjust(LightChannel::warmth, 1);
  check(settings.warmth() == 100 && !settings.adjust(LightChannel::warmth, 1), "warmth saturates at one hundred");
  check(settings.brightness() == 10, "the two controls are independent");
  check(cw2017Percent(0, 0x0D, 0x80, 0) == 0 && cw2017Percent(0, 0x0F, 0x80, 87) == 87,
        "accept zero and a normal running battery reading");
  check(!cw2017Percent(0, 0xA0, 0x80, 0) && !cw2017Percent(0, 0x0D, 0x00, 0) &&
        !cw2017Percent(0xF0, 0x0D, 0x80, 87) && !cw2017Percent(0, 0x0D, 0x80, 101),
        "reject startup, missing calibration, sleeping gauge and out-of-range data");
}

void testKeyboard() {
  Keyboard text(KeyboardMode::text);
  check(text.press({KeyAction::character, U'т'}) && text.press({KeyAction::shift}) &&
        text.press({KeyAction::character, U'ё'}), "edit Cyrillic and shift uppercase");
  check(text.value() == "тЁ" && !text.shifted(), "Shift applies to one character");
  text.press({KeyAction::left});
  text.press({KeyAction::character, U'!'});
  check(text.value() == "т!Ё", "insert at a UTF-8 cursor");
  text.press({KeyAction::left});
  text.press({KeyAction::erase});
  check(text.value() == "!Ё" && text.cursor() == 0, "delete a whole code point");

  Keyboard password(KeyboardMode::password);
  password.press({KeyAction::character, U'ё'});
  password.press({KeyAction::character, U'!'});
  check(password.visible().text() == "**" && password.visible().cursor == 2, "mask characters and their byte lengths");

  std::array<bool, 128> ascii{};
  for (const auto page : {KeyboardPage::english, KeyboardPage::digits, KeyboardPage::symbols}) {
    keyboardKeys(Orientation::portrait, page, [&](Rect, Key key) {
      if (key.action != KeyAction::character || key.character >= ascii.size()) return;
      ascii[key.character] = true;
      if (key.character >= U'a' && key.character <= U'z') ascii[key.character - 32] = true;
    });
  }
  check(std::all_of(ascii.begin() + 32, ascii.begin() + 127, [](bool listed) { return listed; }),
        "every printable ASCII character is reachable from the keyboard");

  Keyboard pair(KeyboardMode::pairing);
  check(!pair.press({KeyAction::character, U'ж'}) && !pair.ready(), "reject invalid pairing characters");
  for (auto ch : std::string_view("12AB3456cdef")) pair.press({KeyAction::character, char32_t(ch)});
  check(pair.value() == "12ab3456cdef" && pair.ready() && pair.visible().text() == "************", "ready with 12 normalized hex digits");
  check(!pair.press({KeyAction::character, U'9'}), "do not overrun the code buffer");
  pair.clear();
  check(pair.value().empty() && !pair.ready(), "clear the secret after submission or cancel");
}

void testNetworkEditor() {
  check(parseBridgeIpv4("192.168.1.3") == std::array<uint8_t, 4>{192, 168, 1, 3}, "parse IPv4 octets");
  for (const auto invalid : {"0.0.0.0", "224.1.1.1", "1.2.3.256", "1.2.3.4.", "1.2.03.4", "1.2.3", "localhost"}) {
    check(!parseBridgeIpv4(invalid), "reject malformed or non-unicast host");
  }
  check(parseBridgePort("65535") == 65535 && !parseBridgePort("65536") && !parseBridgePort("0") &&
        !parseBridgePort("-1"), "accept TCP port range only");
  check(validWifiPassword("") && validWifiPassword("12345678") && validWifiPassword(std::string(64, 'a')) &&
        !validWifiPassword("1234567") && !validWifiPassword(std::string(64, 'x')), "open Wi-Fi, passphrase or hex PSK");
  check(validWifiSsid(std::string(32, 'a')) && !validWifiSsid(std::string(33, 'a')) && !validWifiSsid(""),
        "limit SSID by bytes");

  NetworkEditor editor;
  editor.openWifi("Карманная сеть");
  check(editor.keyboard().value() == "Карманная сеть" && editor.next() == NetworkStep::more &&
        editor.field() == NetworkField::password, "SSID stage advances without applying settings");
  for (const char ch : std::string_view("secret123")) editor.keyboard().press({KeyAction::character, char32_t(ch)});
  check(editor.keyboard().visible().text() == "*********" && editor.next() == NetworkStep::complete &&
        editor.first() == "Карманная сеть", "password stays masked until submitting both Wi-Fi fields");
  editor.cancel();
  check(editor.keyboard().value().empty() && editor.first().empty(), "cancel clears draft");

  editor.openAddress("192.168.0.12", 443);
  check(editor.next() == NetworkStep::more && editor.field() == NetworkField::port && editor.keyboard().value() == "443" &&
        editor.next() == NetworkStep::complete, "address and port staged together");
}

void testDeviceDiscovery() {
  const std::array<uint8_t, 32> pin{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x10, 0x23};
  const BridgeCandidate lan{{192, 168, 1, 20}, 47323};
  const auto local = std::array<uint8_t, 4>{192, 168, 1, 24};
  const auto mask = std::array<uint8_t, 4>{255, 255, 255, 0};
  check(matchesBridgeInstance("pocket32-aabbccddeeff1023-47323", pin, lan.port), "recognize service for configured pin");
  check(!matchesBridgeInstance("pocket32-aabbccddeeff1023-12345", pin, lan.port) &&
        !matchesBridgeInstance("pocket32-aabbccddeeff1123-47323", pin, lan.port), "filter unmatched hints");
  check(localBridgeCandidate(lan, local, mask), "accept a peer on the attached subnet");
  check(!localBridgeCandidate({{192, 168, 2, 20}, 47323}, local, mask) &&
        !localBridgeCandidate({{192, 168, 1, 255}, 47323}, local, mask) &&
        !localBridgeCandidate({local, 47323}, local, mask), "exclude routed, broadcast and self targets");
}

void testShellNavigation() {
  ShellNavigation shell;
  check(shell.screen() == ShellScreen::home && shell.system(), "starts in system Home");
  for (const auto orientation : {Orientation::landscape, Orientation::portrait}) {
    check(!shellHomeTap(orientation, {0, 0}), "blank corners must not open a section");
    for (size_t i = 0; i < shellSections.size(); ++i) {
      const auto cell = shellHomeTile(orientation, i);
      check(cell.width >= 40 && cell.height >= 40 && cell.y + cell.height < logicalHeight(orientation),
            "Home tiles fit both orientations");
      check(shellHomeTap(orientation, {cell.x + 1, cell.y + 1}) == shellSections[i].screen,
            "Home hitboxes and labels share one layout");
    }
    shell.open(ShellScreen::applications);
    const auto fit = shellRowsPerPage(orientation);
    check(shell.move(1, 30, orientation) && shell.first(orientation) == fit, "list moves one page");
    const auto row = shellListRow(orientation, 0);
    const auto connection = shellConnectionButton(orientation, 0);
    check(connection.y + connection.height <= shellActionButton(orientation).y,
          "the network controls and the vault action have separate touch targets");
    const auto clock = shellActionButton(orientation, true, true);
    const auto restart = shellActionButton(orientation, true);
    check(shellSystemTap(orientation, {clock.x + 1, clock.y + 1}, true) == SystemAction::clock &&
          shellSystemTap(orientation, {restart.x + 1, restart.y + 1}, true) == SystemAction::restart,
          "system clock setting and restart are distinct in both orientations");
    check(shellSystemTap(orientation, {clock.x + 1, clock.y + 1}, false) == SystemAction::restart,
          "the restart button uses its full width when the clock editor is unavailable");
    check(shellListTap(orientation, {row.x + 3, row.y + 1}) == 0, "tap a rendered list row");
    check(shell.clamp(1, orientation) && shell.first(orientation) == 0, "removed launchers clamp list offset");
    check(!shell.move(-1, 1, orientation), "cannot navigate before the first row");
    check(shellSwipe({25, 240}, {25, 155}) == 1 && shellSwipe({25, 240}, {100, 243}) == 0,
          "vertical swipe paginates without interpreting a horizontal swipe");
  }
  shell.open(ShellScreen::dashboards);
  check(!shell.system(), "dashboards keep the current profile renderer");
  shell.open(ShellScreen::home);
  check(shell.system() && shell.first(Orientation::portrait) == 0, "return to Home clears list position");
}

void testRecoveryBoot() {
  const auto probe = [](uint32_t now, uint32_t heldMs) {
    const auto start = now;
    size_t waits = 0;
    const bool safe = safeBootRequested([&] { return now; }, [&] { return now - start < heldMs; },
                                        [&](uint32_t ms) { now += ms; ++waits; });
    return std::pair{safe, waits};
  };
  check(probe(0, 0) == std::pair{false, size_t{0}}, "an ordinary boot does not wait");
  check(!probe(0, safeBootHoldMs - 1).first, "release before the threshold keeps normal startup");
  check(probe(0, safeBootHoldMs + 1).first, "held physical key enters safe mode");
  check(probe(std::numeric_limits<uint32_t>::max() - 200, safeBootHoldMs + 1).first,
        "startup hold spans uptime rollover");
  for (const auto section : shellSections) {
    const bool allowed = section.screen == ShellScreen::dashboards || section.screen == ShellScreen::settings;
    check(safeBootScreen(section.screen) == (allowed ? section.screen : ShellScreen::recovery),
          "safe mode cannot open connected screens or the update menu");
  }
  check(safeBootScreen(ShellScreen::home) == ShellScreen::recovery, "system Home returns to recovery");
}

void testDeviceClock() {
  const RtcRegisters leapDay{0x59, 0x58, 0x23, 0x29, 0x04, 0x02, 0x24};
  check(decodeBm8563(0, leapDay) == 1709251139, "decode the last minutes of leap day as a calendar timestamp");
  check(encodeBm8563(1709251139) == leapDay, "register encoding preserves the weekday, date and BCD time");
  check(!decodeBm8563(0x20, leapDay), "a stopped oscillator is not a reference clock");
  auto invalid = leapDay;
  invalid[0] |= 0x80;
  check(!decodeBm8563(0, invalid), "the voltage-low flag invalidates the clock");
  invalid = leapDay;
  invalid[1] = 0x1a;
  check(!decodeBm8563(0, invalid), "invalid BCD is rejected");
  invalid = leapDay;
  invalid[6] = 0x23;
  check(!decodeBm8563(0, invalid), "reject 29 February in a non-leap year");
  invalid = leapDay;
  invalid[5] |= 0x80;
  check(!decodeBm8563(0, invalid), "reject another century");
  check(!encodeBm8563(1577836799) && !encodeBm8563(4102444800), "date range is bounded to 2020–2099");
  check(decodeBm8563(0, *encodeBm8563(4102444799)) == 4102444799, "last second before the century rollover");
  const auto editable = formatRtcUtcInput(1709251139);
  check(std::string_view(editable.data()) == "202402292358" && parseRtcUtcInput(editable.data()) == 1709251080,
        "clock editor uses the RTC date and preserves leap day to the minute");
  check(formatRtcUtcInput(0)[0] == '\0' && !parseRtcUtcInput("202402292399"),
        "clock editor leaves invalid RTC blank and rejects out-of-range input");
  VaultCredentials saved;
  saved.savedUtc = 1709251139;
  check(!vaultClockUsable(saved, 0) && !vaultClockUsable(saved, *parseRtcUtcInput("202402292358")) &&
        vaultClockUsable(saved, *parseRtcUtcInput("202402292359")),
        "clock correction must reach the timestamp stored with verified network settings");
  check(clockMinute(1709251139) == 1438 && clockMinute(0) == -1, "clock rendering requires a valid epoch");
}

void testNetworkVaultFormat() {
  VaultCredentials credentials{};
  credentials.network.port = 47323;
  credentials.network.ip = {192, 168, 1, 20};
  credentials.network.pin.fill(0x9d);
  std::copy_n("Pocket lab", 10, credentials.network.ssid);
  std::copy_n("lab credential", 14, credentials.network.password);
  std::copy_n("192.168.1.20", 12, credentials.network.host);
  std::copy_n("certificate", 11, credentials.network.ca);
  credentials.token.fill('a');
  credentials.token.back() = '\0';
  credentials.savedUtc = firstRtcEpoch + 60;
  VaultPayload payload{};
  check(encodeVaultCredentials(credentials, payload), "serialize a validated credential snapshot");
  VaultCredentials restored{};
  check(decodeVaultCredentials(payload, restored) &&
        std::string_view(restored.network.ssid) == "Pocket lab" &&
        std::string_view(restored.network.password) == "lab credential" &&
        restored.network.ip == credentials.network.ip && restored.network.port == credentials.network.port &&
        restored.network.pin == credentials.network.pin && restored.token == credentials.token &&
        restored.savedUtc == credentials.savedUtc, "restore Wi-Fi, trust and device token with their time floor");
  check(vaultClockUsable(credentials, credentials.savedUtc) &&
        !vaultClockUsable(credentials, credentials.savedUtc - 1), "reject a clock older than the saved snapshot");
  credentials.token.back() = 'a';
  check(!encodeVaultCredentials(credentials, payload), "reject a token without a bounded terminator");
  payload.fill(0);
  check(!decodeVaultCredentials(payload, restored), "reject a malformed decrypted payload");

  VaultSalt salt{};
  VaultNonce nonce{};
  salt[0] = 0x73;
  nonce[0] = 0x7e;
  VaultRecord record{};
  writeVaultHeader(record, 192, salt, nonce);
  const auto header = readVaultHeader(record);
  check(header && header->sequence == 192 && header->salt == salt && header->nonce == nonce,
        "round-trip the versioned authenticated header");
  record[0] = 0;
  check(!readVaultHeader(record), "reject another file format");
  check(validVaultPassphrase("my long phrase 2026") && !validVaultPassphrase("short"),
        "the vault requires a passphrase of at least 16 bytes");
}

void testHostSlots() {
  static_assert(networkHostCount == 4);
  char path[hostPathCapacity]{};
  check(connectionSlotPath(0, "network-a.p32v", path) && std::string_view(path) == "/.pocket32/network-a.p32v",
        "slot 1 keeps the existing encrypted settings");
  check(connectionSlotPath(1, "network-a.p32v", path) && std::string_view(path) == "/.pocket32/host-2/network-a.p32v",
        "other computers use an independent credential namespace");
  check(connectionSlotPath(3, "archive-15-b.bin", path) &&
        std::string_view(path) == "/.pocket32/host-4/archive-15-b.bin",
        "offline profiles are isolated by the same host slot");
  check(!connectionSlotPath(networkHostCount, "network-a.p32v", path), "host index is bounded");
}

void testTrial() {
  using namespace pocket::trial;
  check(layout(0x10000, slotSize, 0x7f0000, slotSize, 0xe000, 8192), "OEM layout");
  check(!layout(0x10000, slotSize, 0x700000, slotSize, 0xe000, 8192), "overlap");
  check(!layout(0x10000, slotSize, 0x7f0000, slotSize, 0x9000, 8192), "wrong metadata");
  check(previous(0, 5, 1, 4, 2) && previous(1, 6, ~0u, 5, ~0u), "both OTA directions");
  check(!previous(1, 5, 1, 4, 2) && !previous(0, 5, 1, 2, 2), "wrong or stale history");
  for (auto bad : {0u, 1u, 3u, 4u, 5u})
    check(!previous(0, 5, 1, 4, bad), "unconfirmed predecessor");
  check(!previous(0, ~0u, 1, ~0u - 1, 2) && !previous(0, 1, 1, 0, 2), "wrap and empty");
  check(restartAllowed(true, false, false) && !restartAllowed(false, false, false) &&
        !restartAllowed(true, true, false) && !restartAllowed(true, false, true), "release side keys");
  check(stockProject("XTEink X4 Pro") && !stockProject("arduino-lib-builder") &&
        !stockProject("ESP32S3_X4_TL") && !stockProject("XTEink X4 Pro fake"), "model");
}

void testWifiTrial() {
  using namespace pocket::trial;
  WifiTrial report;
  check(!report.canCopy() && !report.pending(), "unknown layout blocks copy");
  report.running = 1;
  report.currentState = 1;
  check(!report.canCopy() && !report.pending(), "no trusted OTA history");
  report.history = true;
  check(report.canCopy() && report.pending() && report.other() == 0, "unknown OEM name allows raw copy");
  report.currentState = 2;
  check(!report.pending() && report.canCopy(), "valid running image has no promised fallback");
  report.running = 0;
  check(report.other() == 1, "other direction");
  report.copied = true;
  const auto screen = report.screen();
  check(screen.rowCount <= shellRowsPerPage(Orientation::landscape) && screen.primary.empty() &&
        screen.secondary.empty(), "trial fits both orientations without update actions");
  check(screen.rows[0].find("OTA 0") != std::string_view::npos &&
        screen.rows[1].find("OTA 1") != std::string_view::npos &&
        screen.rows[4].find("PREV.BAK") != std::string_view::npos, "raw copy distinct from image integrity");
  report.running = 2;
  check(!report.canCopy() && !report.pending(), "reject unknown slot");
}

int main() {
  testWifiTrial();
  testTrial();
  testCoordinates();
  testFramebuffer();
  testBitmap();
  testDiagnosticFrame();
  testRefreshCadence();
  testEink();
  testButtonGestures();
  testPower();
  testQuickSettings();
  testKeyboard();
  testNetworkEditor();
  testDeviceDiscovery();
  testShellNavigation();
  testRecoveryBoot();
  testDeviceClock();
  testNetworkVaultFormat();
  testHostSlots();
  std::cout << "18 firmware core scenarios passed\n";
}
