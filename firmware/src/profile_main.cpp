#include "x4pro_hal.hpp"

#include <Arduino.h>
#include <esp_heap_caps.h>
#include <yyjson.h>

#include <cstdio>
#include <ctime>
#include <memory>
#include <new>

#include <pocket32/power.hpp>
#include <pocket32/keyboard.hpp>
#include <pocket32/profile_screen.hpp>
#include <pocket32/recovery.hpp>
#include <pocket32/rtc.hpp>
#include <pocket32/shell.hpp>
#include "../../design-system/generated/eink.h"
#include <default_profile.hpp>

#ifdef POCKET32_WIFI
#include "network_vault_sd.hpp"
#include "profile_cache_sd.hpp"
#include <pocket32/sleep_image.hpp>
#include "sd_update.hpp"
#ifdef POCKET32_WIFI_TRIAL
#include <pocket32/wifi_trial.hpp>
#endif
#include "wifi_bridge.hpp"
#include <SDCardManager.h>
#include <pocket32/bridge_setup.hpp>
#include <pocket32/connection_status.hpp>
#include <pocket32/network_editor.hpp>
#include <pocket32/host_slots.hpp>
#include <pocket32/offline_profiles.hpp>
#include <esp_random.h>
#include <mbedtls/platform_util.h>
#include <sys/time.h>
#endif

namespace {
using namespace pocket;

constexpr uint32_t internal = MALLOC_CAP_INTERNAL | MALLOC_CAP_8BIT;
constexpr uint32_t external = MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT;

void* allocate(void*, size_t size) {
  if (auto* memory = heap_caps_malloc(size, external)) return memory;
  return heap_caps_malloc(size, internal);
}

void* resize(void*, void* memory, size_t, size_t size) {
  if (auto* updated = heap_caps_realloc(memory, size, external)) return updated;
  return heap_caps_realloc(memory, size, internal);
}

void release(void*, void* memory) { heap_caps_free(memory); }

constexpr yyjson_alc profileMemory{allocate, resize, release, nullptr};
Profile profile(&profileMemory);
X4ProHal board;
constexpr size_t powerButton = static_cast<size_t>(Button::power);
std::array<ButtonGestures, powerButton> buttons;
PowerManager power(0);
constexpr uint32_t interactionInterval = 220;
RefreshPlanner refresh(interactionInterval, eink::fullAfter);
PowerSettings powerSettings;
std::optional<PowerSettings> powerDraft;
bool powerSaveError = false;
EinkSettings einkSettings;
std::optional<EinkSettings> einkDraft;
bool einkSaveError = false;
bool forceClear = false;
MonoFrame* submitted = nullptr;
bool firstFrame = true;
MonoFrame* frame = nullptr;
uint8_t* imageScratch = nullptr;
size_t currentPage = 0;
size_t displayedPage = 0;
bool pageChanged = true;
bool sleepFrameSent = false;
bool lightSleepAvailable = true;
bool controlsSuppressed = true;
bool safeBoot = false;
ShellNavigation shell;
#ifdef POCKET32_WIFI_TRIAL
trial::WifiTrial trialReport;
#endif
bool shellDirty = true;
uint32_t shellMinute = 0;
int shellClockMinute = -1;
bool shellUSB = false;
constexpr uint32_t rtcSampleInterval = 1000;
uint32_t rtcSampleAt = 0u - rtcSampleInterval;
int rtcMinute = -1;
int lastMinute = -1;
uint32_t deferredAt=0,deferredInterval=0;
bool dashboardShowsClock = false;
enum class ProfileSource { embedded, card, bridge };
ProfileSource profileSource = ProfileSource::embedded;
QuickSettings quickSettings;
BatteryReading battery;
bool settingsOpen = false;
bool settingsDirty = false;
bool batteryPending = true;
bool dashboardBatteryDirty = false;
uint32_t batterySampleAt = 0;
#ifdef POCKET32_WIFI
std::mutex profileMutex;
DeviceSession session(profile, esp_random(), {
    [](size_t size) { return static_cast<uint8_t*>(heap_caps_malloc(size, external)); },
    [](uint8_t* bytes) { heap_caps_free(bytes); },
});
WifiBridge wifi(session, profileMutex);
std::array<NetworkVault, networkHostCount> hostVaults;
size_t activeHost = 0;
size_t vaultEditorHost = 0;
std::optional<size_t> vaultJobHost;
Keyboard pairingKeyboard(KeyboardMode::pairing);
Keyboard clockKeyboard(KeyboardMode::text);
std::unique_ptr<NetworkSettings> cardSetup;
std::optional<RtcInputTime> cardClock;
std::array<char, 40> setupEndpoint{};
bool editorError = false;
Keyboard vaultKeyboard(KeyboardMode::password);
std::array<char, vaultPassphraseMax> vaultConfirmation{};
size_t vaultConfirmationSize = 0;
std::string_view vaultNotice;
NetworkEditor networkEditor;
enum class EditorScreen { none, pairing, network, vaultCreate, vaultConfirm, vaultOpen, sdClock, sdPairing, systemClock, vaultClock };
EditorScreen editorScreen = EditorScreen::none;
bool editorFromShell = false;
DeviceLink shellLink = DeviceLink::needsPairing;
bool shellWifiConnected = false;
ActionState shellAction = ActionState::idle;
uint32_t shellLaunchers = 0;
uint32_t shellProfileCatalog = 0;
ProfileActivationState shellActivation = ProfileActivationState::idle;
std::string_view profileSelectionNotice;
X4ProProfileStorage storage;
std::optional<SleepImage> sleepImage;
std::optional<ProfileCache> profileCache;
std::optional<OfflineProfiles> offlineProfiles;
char* profileCacheBytes = nullptr;
bool temporaryProfile = false;
uint32_t observedChanges = 0;
uint32_t observedProfile = 0;
bool dashboardStatusDirty = true;
bool lastStale = false;
enum class UpdateScreen { idle, checking, downloading, verifying, ready, confirmation, writing, staged, restarting, failed };
UpdateScreen updateScreen = UpdateScreen::idle;
UpdateResult updateResult{UpdateStatus::missing};
UpdateMemory downloadedUpdate;
NetworkUpdateState shownDownloadState = NetworkUpdateState::idle;
uint32_t shownDownloadStep = 0;
bool updateBootDisplayed = false;
bool updateBootConfirmed = false;
std::array<char, 65> lastProfileId{};
std::array<char, 65> lastPageId{};
#endif

int deviceClockMinute(uint32_t now) {
  const int systemMinute = clockMinute(std::time(nullptr));
  if (systemMinute >= 0) return systemMinute;
  if (now - rtcSampleAt >= rtcSampleInterval) {
    rtcMinute = clockMinute(board.rtcTime().value_or(0));
    rtcSampleAt = now;
  }
  return rtcMinute;
}

std::array<char, 6> clockText(int minute) {
  if (minute < 0) return {};
  const auto digit = [](int value) { return char('0' + value % 10); };
  return {digit(minute / 600), digit(minute / 60), ':', digit(minute % 60 / 10), digit(minute), '\0'};
}

bool pageShowsClock() {
  const auto page = profile.page(currentPage);
  if (!page) return false;
  for (size_t i = 0; i < page->widgetCount; ++i) {
    if (profile.widget(currentPage, i)->kind == WidgetKind::clock) return true;
  }
  return false;
}

#ifdef POCKET32_WIFI
bool syncDeviceClock(int64_t epoch) {
  if (!board.setRtcUtc(epoch)) return false;
  const timeval clock{static_cast<std::time_t>(epoch), 0};
  return settimeofday(&clock, nullptr) == 0;
}

void clearVaultEditor() {
  vaultKeyboard.clear();
  mbedtls_platform_zeroize(vaultConfirmation.data(), vaultConfirmation.size());
  vaultConfirmationSize = 0;
}

void clearCardSetup() {
  clockKeyboard.clear();
  if (cardSetup) mbedtls_platform_zeroize(cardSetup.get(), sizeof(NetworkSettings));
  cardSetup.reset();
  cardClock.reset();
  editorError = false;
}
#endif

void resumeProfile() {
  pageChanged = shellDirty = true;
  controlsSuppressed = true;
#ifdef POCKET32_WIFI
  if (!safeBoot) wifi.setSuspended(false);
#endif
  board.setFrontlight(quickSettings.brightness(), quickSettings.warmth());
}

void showSettings(bool show) {
#ifdef POCKET32_WIFI
  pairingKeyboard.clear();
  clearVaultEditor();
  clearCardSetup();
  networkEditor.cancel();
  editorScreen = EditorScreen::none;
  editorFromShell = false;
#endif
  einkDraft.reset();
  powerDraft.reset();
  settingsOpen = show;
  controlsSuppressed = true;
  if (show) {
    settingsDirty = batteryPending = true;
  } else {
    pageChanged = shellDirty = true;
  }
}

#ifdef POCKET32_WIFI
void abandonUpdate() {
  session.cancelUpdate();
  downloadedUpdate = {};
  if (updateScreen != UpdateScreen::staged) updateScreen = UpdateScreen::idle;
}
#endif

void openShell(ShellScreen screen) {
  if (safeBoot) screen = safeBootScreen(screen);
  if (screen == ShellScreen::settings) {
    showSettings(true);
    return;
  }
#ifdef POCKET32_WIFI
  if (!safeBoot && screen != ShellScreen::updates) abandonUpdate();
  profileSelectionNotice = {};
#endif
  shell.open(screen);
  controlsSuppressed = true;
  if (shell.system()) {
    shellDirty = true;
    if (screen == ShellScreen::system) batteryPending = true;
  } else {
    pageChanged = true;
  }
}

#ifdef POCKET32_WIFI
NetworkVault& activeVault() { return hostVaults[activeHost]; }

void loadHostProfiles() {
  if (!profileCacheBytes) return;
  storage.host(activeHost);
  profileCache.emplace(storage, profileCacheBytes);
  offlineProfiles.emplace(storage, profileCacheBytes, &profileMemory);
  offlineProfiles->scan();
  if (profileCache->load(profile)) {
    profileSource = ProfileSource::card;
    if (!offlineProfiles->contains(profile.id()) && !offlineProfiles->save(profile)) {
      Serial.println("Pocket32 microSD legacy profile archive failed");
    }
  } else if (const auto newest = offlineProfiles->profile(0)) {
    const auto restored = offlineProfiles->select(profile, newest->id, *profileCache);
    if (restored != OfflineSelection::missing) {
      profileSource = ProfileSource::card;
      temporaryProfile = restored == OfflineSelection::temporary;
    }
  }
  wifi.useProfileCache(*profileCache, *offlineProfiles);
}

void activateHost(size_t slot) {
  if (slot != activeHost) {
    activeVault().lock();
    activeHost = slot;
    wifi.useVault(activeVault());
    profile.clear();
    const std::string_view json(reinterpret_cast<const char*>(defaultProfile), sizeof(defaultProfile));
    profile.load(json, true);
    profileSource = ProfileSource::embedded;
    temporaryProfile = false;
    currentPage = displayedPage = 0;
    observedProfile = session.profileChanges();
    lastProfileId.fill('\0');
    lastPageId.fill('\0');
    loadHostProfiles();
  }
  openShell(ShellScreen::connections);
}

void showEditor(EditorScreen screen) {
  pairingKeyboard.clear();
  clearVaultEditor();
  networkEditor.cancel();
  clockKeyboard.clear();
  editorError = false;
  editorScreen = screen;
  controlsSuppressed = true;
  settingsDirty = true;
}

void closeEditor() {
  if (editorFromShell) showSettings(false);
  else showEditor(EditorScreen::none);
}

bool isClockEditor(EditorScreen screen) {
  return screen == EditorScreen::sdClock || screen == EditorScreen::systemClock || screen == EditorScreen::vaultClock;
}

void showClockEditor(EditorScreen screen) {
  showEditor(screen);
  const auto utc = formatRtcUtcInput(board.rtcTime().value_or(0));
  clockKeyboard.start(KeyboardMode::text, utc.data(), KeyboardPage::digits);
}

Keyboard& editorKeyboard() {
  if (editorScreen == EditorScreen::pairing || editorScreen == EditorScreen::sdPairing) return pairingKeyboard;
  if (isClockEditor(editorScreen)) return clockKeyboard;
  if (editorScreen == EditorScreen::network) return networkEditor.keyboard();
  return vaultKeyboard;
}

KeyboardPrompt networkPrompt() {
  const bool ready = networkEditor.ready();
  switch (networkEditor.field()) {
    case NetworkField::ssid: return {pocket::tr("Имя сети Wi-Fi"), pocket::tr("До 32 байт"), ready};
    case NetworkField::password: return {pocket::tr("Пароль Wi-Fi"), pocket::tr("8-63 байта, 64 hex или пусто"), ready};
    case NetworkField::host: return {"IPv4 Bridge", pocket::tr("Например 192.168.1.20"), ready};
    case NetworkField::port: return {pocket::tr("Порт Bridge"), pocket::tr("От 1 до 65535"), ready};
  }
  return {};
}

KeyboardPrompt editorPrompt() {
  if (editorScreen == EditorScreen::network) return networkPrompt();
  if (isClockEditor(editorScreen)) {
    std::string_view hint = pocket::tr("Укажите текущее время UTC");
    if (editorScreen == EditorScreen::sdClock) hint = setupEndpoint.data();
    if (editorError) hint = pocket::tr("Не удалось записать RTC");
    return {pocket::tr("UTC · ГГГГММДДЧЧММ"), hint, parseRtcUtcInput(clockKeyboard.value()).has_value()};
  }
  const auto ready = validVaultPassphrase(vaultKeyboard.value());
  switch (editorScreen) {
    case EditorScreen::sdPairing:
      return {pocket::tr("Код Bridge"), editorError ? pocket::tr("Проверьте файл и время") : pocket::tr("12 шестнадцатеричных цифр"), pairingKeyboard.ready()};
    case EditorScreen::vaultCreate: return {pocket::tr("Пароль хранилища"), pocket::tr("От 16 байт. Запомните пароль."), ready};
    case EditorScreen::vaultConfirm: return {pocket::tr("Повторите пароль"), pocket::tr("От 16 байт"), ready};
    case EditorScreen::vaultOpen: return {pocket::tr("Разблокировать microSD"), pocket::tr("Пароль сетевых настроек"), ready};
    default: return {};
  }
}

std::string_view vaultAction() {
  const auto& vault = activeVault();
  if (!vault.available() || vaultJobHost) return {};
  if (vault.active() && wifi.vaultPending() && wifi.canSaveVault()) return pocket::tr("Повторить сохранение");
  if (vault.exists()) return !wifi.configured() ? pocket::tr("Разблокировать") : std::string_view{};
  return wifi.canSaveVault() ? pocket::tr("Зашифровать настройки") : std::string_view{};
}

bool canSetUpFromCard() {
  return !safeBoot && !vaultJobHost && wifi.canStartCardSetup();
}

void beginCardSetup() {
  if (!canSetUpFromCard()) return;
  auto file = SdMan.open(bridgeSetupPath, O_RDONLY);
  if (!file || !file.isFile()) {
    vaultNotice = pocket::tr("Нет pocket32-setup.json");
    shellDirty = controlsSuppressed = true;
    return;
  }
  const auto length = file.fileSize();
  std::unique_ptr<char[]> input(length && length <= bridgeSetupMaxBytes ? new (std::nothrow) char[size_t(length)] : nullptr);
  std::unique_ptr<NetworkSettings> setup(new (std::nothrow) NetworkSettings);
  if (!input || !setup || file.read(input.get(), size_t(length)) != int(length) ||
      !parseBridgeSetup(std::string_view(input.get(), size_t(length)), *setup)) {
    vaultNotice = pocket::tr("Неверный файл настройки");
    shellDirty = controlsSuppressed = true;
    return;
  }
  showSettings(true);
  editorFromShell = true;
  vaultNotice = {};
  cardSetup = std::move(setup);
  std::snprintf(setupEndpoint.data(), setupEndpoint.size(), "Bridge %s:%u", cardSetup->host, unsigned(cardSetup->port));
  showClockEditor(EditorScreen::sdClock);
}

void openHostVault(size_t slot, EditorScreen screen) {
  showSettings(true);
  editorFromShell = true;
  vaultEditorHost = slot;
  if (screen == EditorScreen::vaultClock ||
      (screen == EditorScreen::vaultOpen && !validRtcEpoch(board.rtcTime().value_or(0)))) {
    showClockEditor(EditorScreen::vaultClock);
  } else {
    showEditor(screen);
  }
}

void selectHost(size_t slot) {
  if (slot >= hostVaults.size() || vaultJobHost) return;
  if (slot == activeHost && wifi.configured()) {
    openShell(ShellScreen::connections);
    return;
  }
  if (hostVaults[slot].exists()) {
    openHostVault(slot, EditorScreen::vaultOpen);
    return;
  }
  if (slot != activeHost) wifi.disconnectHost();
  activateHost(slot);
  vaultNotice = pocket::tr("Выберите настройку с microSD");
}

void submitVaultEntry(std::string_view phrase) {
  if (!validVaultPassphrase(phrase)) return;
  if (editorScreen == EditorScreen::vaultCreate) {
    std::copy(phrase.begin(), phrase.end(), vaultConfirmation.begin());
    vaultConfirmationSize = phrase.size();
    vaultKeyboard.clear();
    editorScreen = EditorScreen::vaultConfirm;
    controlsSuppressed = settingsDirty = true;
    return;
  }
  VaultSalt salt{};
  const bool open = editorScreen == EditorScreen::vaultOpen;
  if (!open) {
    if (phrase != std::string_view(vaultConfirmation.data(), vaultConfirmationSize)) {
      vaultNotice = pocket::tr("Пароли не совпали");
      closeEditor();
      return;
    }
    if (!wifi.canSaveVault() || !board.setRtcUtc(std::time(nullptr))) {
      vaultNotice = pocket::tr("Нужны связь с Bridge и часы RTC");
      closeEditor();
      return;
    }
    esp_fill_random(salt.data(), salt.size());
  }
  if (hostVaults[vaultEditorHost].begin(phrase, open, salt)) {
    vaultJobHost = vaultEditorHost;
    vaultNotice = pocket::tr("Проверяем пароль…");
  } else {
    vaultNotice = pocket::tr("Хранилище недоступно");
  }
  closeEditor();
}

void finishVaultJob() {
  if (!vaultJobHost) return;
  const auto slot = *vaultJobHost;
  auto& vault = hostVaults[slot];
  const auto state = vault.jobState();
  if (state == VaultJobState::idle || state == VaultJobState::working) return;
  bool restored = false;
  bool needsClock = false;
  if (const auto* credentials = vault.opened()) {
    const auto rtc = board.rtcTime().value_or(0);
    if (!vaultClockUsable(*credentials, rtc)) {
      vaultNotice = pocket::tr("Исправьте UTC в «О системе»");
      needsClock = true;
    }
    else if ((restored = wifi.restoreVault(*credentials, rtc))) vaultNotice = pocket::tr("Настройки восстановлены");
    else vaultNotice = pocket::tr("Не удалось восстановить подключение");
  } else if (state == VaultJobState::ready) {
    vaultNotice = wifi.saveVault() ? pocket::tr("Хранилище создано") : pocket::tr("Не удалось сохранить на microSD");
  } else {
    vaultNotice = pocket::tr("Неверный пароль или повреждена запись");
  }
  vault.finish(restored);
  vaultJobHost.reset();
  if (restored) activateHost(slot);
  else if (needsClock && !settingsOpen && (shell.screen() == ShellScreen::connections || shell.screen() == ShellScreen::hosts)) {
    openHostVault(slot, EditorScreen::vaultClock);
  }
  shellDirty = true;
  if (shell.screen() == ShellScreen::connections || shell.screen() == ShellScreen::hosts) controlsSuppressed = true;
}

void pressEditorKey(Key key) {
  if (key.action == KeyAction::cancel) {
    closeEditor();
    return;
  }
  auto& keyboard = editorKeyboard();
  if (key.action != KeyAction::enter) {
    if (keyboard.press(key)) {
      settingsDirty = true;
      editorError = false;
    }
    return;
  }
  if (isClockEditor(editorScreen)) {
    const auto utc = parseRtcUtcInput(keyboard.value());
    if (!utc) return;
    if (editorScreen == EditorScreen::sdClock) {
      cardClock = RtcInputTime{*utc, uint32_t(millis())};
      showEditor(EditorScreen::network);
      networkEditor.openWifi({});
      return;
    }
    if (!syncDeviceClock(*utc)) {
      editorError = settingsDirty = true;
      return;
    }
    if (editorScreen == EditorScreen::vaultClock) {
      vaultNotice = {};
      showEditor(EditorScreen::vaultOpen);
    } else {
      closeEditor();
    }
    return;
  }
  if (editorScreen == EditorScreen::sdPairing) {
    if (!keyboard.ready()) return;
    if (!canSetUpFromCard()) {
      vaultNotice = pocket::tr("Мастер закрыт: слот уже используется");
      closeEditor();
      return;
    }
    const auto utc = cardClock ? cardClock->at(millis()) : std::nullopt;
    if (cardSetup && utc && wifi.startCardSetup(*cardSetup, keyboard.value(), *utc, syncDeviceClock)) closeEditor();
    else editorError = settingsDirty = true;
    return;
  }
  if (editorScreen == EditorScreen::pairing) {
    if (keyboard.ready() && wifi.renewPairingCode(keyboard.value())) closeEditor();
    return;
  }
  if (editorScreen != EditorScreen::network) {
    submitVaultEntry(keyboard.value());
    return;
  }
  switch (networkEditor.next()) {
    case NetworkStep::invalid: return;
    case NetworkStep::more:
      controlsSuppressed = settingsDirty = true;
      return;
    case NetworkStep::complete:
      if (networkEditor.field() == NetworkField::password) {
        if (cardSetup) {
          std::copy(networkEditor.first().begin(), networkEditor.first().end(), cardSetup->ssid);
          std::copy(keyboard.value().begin(), keyboard.value().end(), cardSetup->password);
          showEditor(EditorScreen::sdPairing);
          return;
        }
        if (!wifi.updateWifi(networkEditor.first(), keyboard.value())) return;
      } else {
        const auto port = parseBridgePort(keyboard.value());
        if (!port || !wifi.updateAddress(networkEditor.first(), *port)) return;
      }
      closeEditor();
      return;
  }
}
#endif

bool saveEink(EinkSettings next) {
#ifdef POCKET32_WIFI
  const bool saved = !safeBoot && storage.saveEink(next);
  if (saved) einkSettings = next;
  session.setEinkSettings(einkSettings, saved);
  return saved;
#else
  einkSettings = next;
  return true;
#endif
}

void editEink(Orientation orientation, Point point) {
  switch (einkTap(*einkDraft, orientation, point)) {
    case EinkHit::none: return;
    case EinkHit::adjust: einkSaveError = false; break;
    case EinkHit::clear:
      forceClear = true;
      showSettings(false);
      return;
    case EinkHit::save:
      einkSaveError = !saveEink(*einkDraft);
      if (einkSaveError) break;
      [[fallthrough]];
    case EinkHit::cancel:
      einkDraft.reset();
      controlsSuppressed = true;
      break;
  }
  settingsDirty = true;
}

bool savePower(PowerSettings next) {
#ifdef POCKET32_WIFI
  const bool saved = !safeBoot && storage.savePower(next);
  session.setPowerSettings(saved ? next : powerSettings, saved);
  if (!saved) return false;
#endif
  powerSettings = next;
  power.configure(next, millis());
  return true;
}

void editPower(Orientation orientation, Point point) {
  switch (powerTap(*powerDraft, orientation, point)) {
    case PowerHit::none: return;
    case PowerHit::adjust: powerSaveError = false; break;
    case PowerHit::save:
      powerSaveError = !savePower(*powerDraft);
      if (powerSaveError) break;
      [[fallthrough]];
    case PowerHit::cancel: powerDraft.reset(); break;
  }
  settingsDirty = controlsSuppressed = true;
}

void adjustSettings(SettingsHit hit) {
  bool changed = false;
  switch (hit) {
    case SettingsHit::power:
      powerDraft = powerSettings;
      powerSaveError = false;
      settingsDirty = controlsSuppressed = true;
      return;
    case SettingsHit::eink:
      einkDraft = einkSettings;
      einkSaveError = false;
      settingsDirty = controlsSuppressed = true;
      return;
    case SettingsHit::close: showSettings(false); return;
    case SettingsHit::home: showSettings(false); openShell(ShellScreen::home); return;
    case SettingsHit::pairing:
#ifdef POCKET32_WIFI
      showEditor(EditorScreen::pairing);
#endif
      return;
    case SettingsHit::wifi:
    case SettingsHit::address:
#ifdef POCKET32_WIFI
      {
        const auto connection = wifi.connectionView();
        showEditor(EditorScreen::network);
        if (hit == SettingsHit::wifi) networkEditor.openWifi(connection.ssid);
        else networkEditor.openAddress(connection.host, connection.port);
      }
#endif
      return;
    case SettingsHit::brightnessDown: changed = quickSettings.adjust(LightChannel::brightness, -1); break;
    case SettingsHit::brightnessUp: changed = quickSettings.adjust(LightChannel::brightness, 1); break;
    case SettingsHit::warmthDown: changed = quickSettings.adjust(LightChannel::warmth, -1); break;
    case SettingsHit::warmthUp: changed = quickSettings.adjust(LightChannel::warmth, 1); break;
    case SettingsHit::none: return;
  }
  if (!changed) return;
  board.setFrontlight(quickSettings.brightness(), quickSettings.warmth());
  settingsDirty = true;
}

void apply(const PageInput& action) {
  if (action.page && *action.page != currentPage) {
    currentPage = *action.page;
    pageChanged = controlsSuppressed = true;
  }
  if (!safeBoot && !action.action.empty()) {
#ifdef POCKET32_WIFI
    session.action(action.action);
#else
    Serial.printf("Bridge disconnected. Action %.*s is unavailable.\n",
                  int(action.action.size()), action.action.data());
#endif
  }
}
#ifdef POCKET32_WIFI
bool updateLocalWork() {
  return updateScreen == UpdateScreen::checking || updateScreen == UpdateScreen::verifying ||
         updateScreen == UpdateScreen::writing || updateScreen == UpdateScreen::restarting;
}

bool updateBusy() { return updateLocalWork() || updateScreen == UpdateScreen::downloading; }

bool networkUpdateButton() {
  return hasUpdateTrust() && session.link() == DeviceLink::online &&
         (updateScreen == UpdateScreen::idle || updateScreen == UpdateScreen::failed);
}

void beginNetworkUpdate() {
  if (!networkUpdateButton() || !session.beginUpdate(installedUpdateRelease())) return;
  shownDownloadState = NetworkUpdateState::idle;
  shownDownloadStep = 0;
  updateScreen = UpdateScreen::downloading;
  shellDirty = controlsSuppressed = true;
}

void selectUpdateAction() {
  if (!hasUpdateTrust()) return;
  switch (updateScreen) {
    case UpdateScreen::idle:
    case UpdateScreen::failed: updateScreen = UpdateScreen::checking; break;
    case UpdateScreen::downloading: abandonUpdate(); break;
    case UpdateScreen::ready: updateScreen = UpdateScreen::confirmation; break;
    case UpdateScreen::confirmation: updateScreen = UpdateScreen::writing; break;
    case UpdateScreen::staged: updateScreen = UpdateScreen::restarting; break;
    default: return;
  }
  shellDirty = controlsSuppressed = true;
}

uint32_t downloadPercent() {
  const auto& transfer = session.networkUpdate();
  return transfer.size() == 0 ? 0 : 100 * transfer.downloaded() / transfer.size();
}

void setUpdateFailure(UpdateStatus status) {
  abandonUpdate();
  updateResult = {status};
  updateScreen = UpdateScreen::failed;
  shellDirty = controlsSuppressed = true;
}

void advanceNetworkUpdate(std::unique_lock<std::mutex>& lock) {
  const auto& transfer = session.networkUpdate();
  const auto state = transfer.state();
  const auto step = downloadPercent() / 10;
  if (state != shownDownloadState || step != shownDownloadStep) shellDirty = true;
  shownDownloadState = state;
  shownDownloadStep = step;
  switch (state) {
    case NetworkUpdateState::offered: {
      if (shellDirty || !board.ready()) return;
      const auto offer = transfer.offer();
      lock.unlock();
      const auto header = inspectUpdateOffer(offer.header);
      lock.lock();
      if (header.status != UpdateStatus::ready) setUpdateFailure(header.status);
      else if (!session.acceptUpdate(offer)) {
        setUpdateFailure(transfer.state() == NetworkUpdateState::memory ? UpdateStatus::memory : UpdateStatus::downloadFailed);
      }
      return;
    }
    case NetworkUpdateState::ready:
      downloadedUpdate = session.takeUpdate();
      updateScreen = UpdateScreen::verifying;
      shellDirty = controlsSuppressed = true;
      return;
    case NetworkUpdateState::unavailable: setUpdateFailure(UpdateStatus::noOffer); return;
    case NetworkUpdateState::memory: setUpdateFailure(UpdateStatus::memory); return;
    case NetworkUpdateState::invalid:
    case NetworkUpdateState::interrupted: setUpdateFailure(UpdateStatus::downloadFailed); return;
    default: return;
  }
}

std::string_view updateMessage(UpdateStatus status) {
  switch (status) {
    case UpdateStatus::missing: return pocket::tr("Нет файла pocket32-update.p32u");
    case UpdateStatus::untrusted: return pocket::tr("Ключ обновлений недоступен");
    case UpdateStatus::format: return pocket::tr("Формат пакета не поддерживается");
    case UpdateStatus::signature: return pocket::tr("Подпись не подтверждена");
    case UpdateStatus::capacity: return pocket::tr("Файл не помещается в слот");
    case UpdateStatus::older: return pocket::tr("Сборка уже установлена или старее");
    case UpdateStatus::incompatible: return pocket::tr("Образ несовместим");
    case UpdateStatus::hash: return pocket::tr("Хеш образа не совпадает");
    case UpdateStatus::readFailed: return pocket::tr("Ошибка чтения microSD");
    case UpdateStatus::noSlot: return pocket::tr("Нет пригодного слота OTA");
    case UpdateStatus::existingFirmware: return pocket::tr("В другом слоте сторонняя прошивка");
    case UpdateStatus::lowPower: return pocket::tr("Нужны USB или заряд от 30%");
    case UpdateStatus::changed: return pocket::tr("Пакет изменился. Проверьте снова");
    case UpdateStatus::writeFailed: return pocket::tr("Ошибка подготовки слота");
    case UpdateStatus::noOffer: return pocket::tr("На Bridge нет более новой сборки");
    case UpdateStatus::downloadFailed: return pocket::tr("Загрузка с Bridge прервана");
    case UpdateStatus::memory: return pocket::tr("Мало PSRAM для сетевого пакета");
    default: return {};
  }
}

void runUpdate() {
  if (updateScreen == UpdateScreen::restarting) {
    rebootIntoUpdate();
  } else if (updateScreen == UpdateScreen::checking || updateScreen == UpdateScreen::verifying) {
    updateResult = downloadedUpdate ? inspectUpdateSource(downloadedUpdate) : inspectSDUpdate();
    updateScreen = updateResult.status == UpdateStatus::ready ? UpdateScreen::ready : UpdateScreen::failed;
    if (updateScreen == UpdateScreen::failed) downloadedUpdate = {};
  } else if (updateScreen == UpdateScreen::writing) {
    const auto battery = board.battery();
    const bool powered = static_cast<bool>(Serial) || battery.percent.value_or(0) >= 30;
    updateResult.status = downloadedUpdate ? installUpdateSource(downloadedUpdate, updateResult.info, powered)
                                          : installSDUpdate(updateResult.info, powered);
    updateScreen = updateResult.status == UpdateStatus::staged ? UpdateScreen::staged : UpdateScreen::failed;
    downloadedUpdate = {};
  }
  shellDirty = controlsSuppressed = true;
}

std::optional<LauncherSection> launcherSectionForScreen() {
  if (shell.screen() == ShellScreen::applications) return LauncherSection::applications;
  if (shell.screen() == ShellScreen::media) return LauncherSection::media;
  return std::nullopt;
}

std::string_view linkLabel() {
  if (!wifi.configured()) {
    if (activeVault().exists()) return pocket::tr("Разблокируйте настройки");
    if (canSetUpFromCard()) return pocket::tr("Настройте Bridge с microSD");
    return pocket::tr("Подключите microSD или USB");
  }
  const auto link = session.link();
  return bridgeStatusLabel(link, shellWifiConnected, link == DeviceLink::online && session.readings().mock);
}

std::string_view actionNotice() {
  switch (session.actionState()) {
    case ActionState::pending:
    case ActionState::running: return pocket::tr("Выполняется");
    case ActionState::completed: return pocket::tr("Выполнено");
    case ActionState::failed: return pocket::tr("Действие отклонено");
    case ActionState::interrupted: return pocket::tr("Ответ потерян");
    default: return {};
  }
}
#endif

#ifdef POCKET32_WIFI
bool localProfileLibrary() {
  return session.link() != DeviceLink::online && offlineProfiles && offlineProfiles->count() != 0;
}

bool showProfileLibrary() {
  return shell.screen() == ShellScreen::profiles && (session.availableProfileCount() != 0 || localProfileLibrary());
}

std::optional<AvailableProfile> shellProfile(size_t index) {
  if (!localProfileLibrary()) return session.availableProfile(index);
  if (const auto entry = offlineProfiles->profile(index)) return AvailableProfile{entry->id, entry->title};
  return std::nullopt;
}

void selectOfflineProfile(std::string_view id) {
  const auto selected = offlineProfiles->select(profile, id, *profileCache);
  if (selected == OfflineSelection::missing) {
    profileSelectionNotice = pocket::tr("Копия профиля недоступна");
    shellDirty = true;
    return;
  }
  temporaryProfile = selected == OfflineSelection::temporary;
  profileSource = ProfileSource::card;
  currentPage = displayedPage = 0;
  openShell(ShellScreen::dashboards);
}
#endif

size_t shellItems() {
#ifdef POCKET32_WIFI
  if (shell.screen() == ShellScreen::hosts) return hostVaults.size();
  if (showProfileLibrary()) return localProfileLibrary() ? offlineProfiles->count() : session.availableProfileCount();
  if (const auto section = launcherSectionForScreen()) return session.launcherCount(*section);
#endif
  if (shell.screen() == ShellScreen::profiles || shell.screen() == ShellScreen::profilePages) return profile.pageCount();
  return 0;
}

void changeShellPage(int direction) {
  if (shell.move(direction, shellItems(), profile.orientation())) {
    shellDirty = true;
    controlsSuppressed = true;
  }
}

void shellButton(Button key, Gesture gesture) {
  if (gesture == Gesture::none) return;
  if (key == Button::home) {
    if (gesture == Gesture::longPress) showSettings(true);
    else if (gesture == Gesture::shortPress && shell.screen() != ShellScreen::home &&
             shell.screen() != ShellScreen::recovery) openShell(ShellScreen::home);
  } else if (gesture == Gesture::shortPress) {
    changeShellPage(key == Button::right ? 1 : -1);
  }
}

bool systemClockAvailable() {
#ifdef POCKET32_WIFI
  return !safeBoot;
#else
  return false;
#endif
}

void shellTouch(const PanelGesture& panel, bool configured) {
  const auto orientation = profile.orientation();
  const auto point = fromNative(panel.last, orientation);
  if (panel.swipe) {
    changeShellPage(shellSwipe(fromNative(panel.first, orientation), point));
    return;
  }
  if (shell.screen() == ShellScreen::home) {
    if (const auto screen = shellHomeTap(orientation, point)) openShell(*screen);
    return;
  }
  if (shell.screen() == ShellScreen::recovery) {
    switch (recoveryTap(orientation, point)) {
      case RecoveryAction::dashboards: openShell(ShellScreen::dashboards); break;
      case RecoveryAction::restart: ESP.restart(); break;
      case RecoveryAction::none: break;
    }
    return;
  }
  if (shellContains(shellHomeButton(orientation), point)) {
    openShell(ShellScreen::home);
    return;
  }
  if (shell.screen() == ShellScreen::system) {
    switch (shellSystemTap(orientation, point, systemClockAvailable())) {
      case SystemAction::restart: ESP.restart(); break;
      case SystemAction::clock:
#ifdef POCKET32_WIFI
        showSettings(true);
        editorFromShell = true;
        showClockEditor(EditorScreen::systemClock);
#endif
        break;
      case SystemAction::none: break;
    }
    return;
  }
#ifdef POCKET32_WIFI
  if (shell.screen() == ShellScreen::updates) {
    const bool split = networkUpdateButton();
    if (split && shellContains(shellActionButton(orientation, true, true), point)) beginNetworkUpdate();
    else if (shellContains(shellActionButton(orientation, split), point)) selectUpdateAction();
    return;
  }
  if (shell.screen() == ShellScreen::connections && activeVault().available()) {
    const bool card = canSetUpFromCard();
    const bool split = card || !vaultAction().empty();
    if (shellContains(shellActionButton(orientation, split), point)) {
      openShell(ShellScreen::hosts);
      return;
    }
    if (split && shellContains(shellActionButton(orientation, true, true), point)) {
      if (card) beginCardSetup();
      else if (activeVault().active()) {
        vaultNotice = wifi.saveVault() ? pocket::tr("Настройки сохранены") : pocket::tr("Не удалось сохранить на microSD");
        shellDirty = controlsSuppressed = true;
      } else {
        openHostVault(activeHost, activeVault().exists() ? EditorScreen::vaultOpen : EditorScreen::vaultCreate);
      }
      return;
    }
  }
#endif
  if (shellContains(shellPageButton(orientation, true), point)) changeShellPage(1);
  if (shellContains(shellPageButton(orientation, false), point)) changeShellPage(-1);
  if (shell.screen() == ShellScreen::connections && configured) {
#ifdef POCKET32_WIFI
    constexpr std::array hits{SettingsHit::wifi, SettingsHit::address, SettingsHit::pairing};
    for (size_t i = 0; i < hits.size(); ++i) {
      if (!shellContains(shellConnectionButton(orientation, i), point)) continue;
      showSettings(true);
      editorFromShell = true;
      adjustSettings(hits[i]);
      return;
    }
#endif
  }
  if (const auto row = shellListTap(orientation, point)) {
    const auto index = shell.first(orientation) + *row;
    if (index >= shellItems()) return;
#ifdef POCKET32_WIFI
    if (shell.screen() == ShellScreen::hosts) {
      selectHost(index);
      return;
    }
    if (showProfileLibrary()) {
      if (session.activatingProfile()) return;
      const auto item = shellProfile(index);
      if (!item) return;
      if (item->id == profile.id()) openShell(ShellScreen::profilePages);
      else if (localProfileLibrary()) selectOfflineProfile(item->id);
      else {
        profileSelectionNotice = session.beginProfileActivation(item->id) ? pocket::tr("Переключаем профиль…") : pocket::tr("Дождитесь завершения действия");
        shellDirty = controlsSuppressed = true;
      }
      return;
    }
#endif
    if (shell.screen() == ShellScreen::profiles || shell.screen() == ShellScreen::profilePages) {
      currentPage = index;
      openShell(ShellScreen::dashboards);
      return;
    }
#ifdef POCKET32_WIFI
    if (const auto section = launcherSectionForScreen()) {
      if (const auto item = session.launcher(*section, index)) session.action(item->id);
    }
#endif
  }
}

void drawSystemShell(uint32_t now, [[maybe_unused]] bool configured, bool usbConnected) {
  const auto orientation = profile.orientation();
  ShellReadings view;
  view.itemCount = shellItems();
  shell.clamp(view.itemCount, orientation);
  const auto addRow = [&view](std::string_view text) { view.rows[view.rowCount++] = text; };
  const auto list = [&] {
    view.list = true;
    return std::min(shellRowsPerPage(orientation), view.itemCount - std::min(view.itemCount, shell.first(orientation)));
  };
#ifdef POCKET32_WIFI
  char wifiLine[74]{};
  char hostLine[60]{};
  std::array<std::array<char, 80>, networkHostCount> hostRows{};
  char releaseLine[56]{};
  char candidateLine[56]{};
  char downloadLine[56]{};
#endif
  char hardware[64]{};
  char storageLine[72]{};
  char powerLine[55]{};
  char uptime[72]{};
#ifdef POCKET32_WIFI
  view.footer = linkLabel();
#ifdef POCKET32_WIFI_TRIAL
  constexpr auto abi = "x4pro-wifi-trial";
  view.footer = pocket::tr("Пробный режим");
#else
  constexpr auto abi = "x4pro-wifi";
#endif
#else
  view.footer = pocket::tr("Автономная сборка");
  constexpr auto abi = "x4pro-profile";
#endif
  switch (shell.screen()) {
    case ShellScreen::recovery:
      view = recoveryReadings();
      break;
    case ShellScreen::profiles:
    case ShellScreen::profilePages: {
#ifdef POCKET32_WIFI
      if (showProfileLibrary()) {
        const auto source = localProfileLibrary() ? pocket::tr("Профили на microSD") : pocket::tr("Общий профиль Bridge");
        view.subtitle = profileSelectionNotice.empty() ? source : profileSelectionNotice;
        view.footer = pocket::tr("Текущий отмечен слева");
        const auto first = shell.first(orientation);
        const auto count = list();
        for (size_t i = 0; i < count; ++i) {
          const auto item = shellProfile(first + i);
          addRow(item->title);
          if (item->id == profile.id()) view.selected = i;
        }
        break;
      }
#endif
      view.subtitle = profile.title();
#ifdef POCKET32_WIFI
      if (!profileSelectionNotice.empty()) view.subtitle = profileSelectionNotice;
#endif
      if (profileSource == ProfileSource::embedded) view.footer = pocket::tr("Встроенный профиль");
      else if (profileSource == ProfileSource::card) view.footer = pocket::tr("Снимок с microSD");
      else view.footer = pocket::tr("Профиль Bridge");
      const auto first = shell.first(orientation);
      const auto count = list();
      for (size_t i = 0; i < count; ++i) {
        addRow(profile.page(first + i)->title);
        if (first + i == currentPage) view.selected = i;
      }
      break;
    }
    case ShellScreen::applications:
    case ShellScreen::media: {
#ifdef POCKET32_WIFI
      view.subtitle = session.link() == DeviceLink::online ? actionNotice() : linkLabel();
      const auto section = *launcherSectionForScreen();
      const auto count = list();
      for (size_t i = 0; i < count; ++i) addRow(session.launcher(section, shell.first(orientation) + i)->label);
      if (count == 0 && session.link() == DeviceLink::online) addRow(pocket::tr("Нет разрешённых действий в профиле"));
#else
      addRow(pocket::tr("Действия доступны в сетевой сборке"));
#endif
      break;
    }
    case ShellScreen::scripts:
      addRow(pocket::tr("Сценарии запускаются в локальной Studio"));
      break;
    case ShellScreen::connections:
#ifdef POCKET32_WIFI
      view.subtitle = linkLabel();
      if (activeVault().available()) view.primary = pocket::tr("Компьютеры");
      view.secondary = canSetUpFromCard() ? pocket::tr("Настройка с microSD") : vaultAction();
      if (activeVault().active() && wifi.vaultPending()) view.footer = pocket::tr("На карте прежние настройки");
      else if (!vaultNotice.empty()) view.footer = vaultNotice;
      else if (activeVault().active()) view.footer = pocket::tr("Настройки зашифрованы на microSD");
      if (activeVault().available()) {
        auto& label = hostRows[activeHost];
        std::snprintf(label.data(), label.size(), pocket::tr("Компьютер %u"), unsigned(activeHost + 1));
        addRow(label.data());
      }
      if (configured) {
        const auto connection = wifi.connectionView();
        std::snprintf(wifiLine, sizeof(wifiLine), "Wi-Fi: %.*s", int(connection.ssid.size()), connection.ssid.data());
        std::snprintf(hostLine, sizeof(hostLine), "Bridge: %.*s:%u", int(connection.host.size()),
                      connection.host.data(), unsigned(connection.port));
        addRow(wifiLine);
        addRow(hostLine);
        view.connectionControls = true;
      } else {
        if (activeVault().exists()) addRow(pocket::tr("На microSD сохранены настройки"));
        else {
          addRow(canSetUpFromCard() ? pocket::tr("Параметры Bridge с microSD") :
                (usbConnected ? pocket::tr("USB подключён") : pocket::tr("Подключите microSD или USB")));
          addRow(pocket::tr("Параметры выдаёт Pocket Bridge"));
        }
      }
#else
      addRow(pocket::tr("Wi-Fi доступен в сетевой сборке"));
#endif
      break;
    case ShellScreen::hosts:
#ifdef POCKET32_WIFI
      view.subtitle = pocket::tr("Выберите компьютер");
      view.itemCount = hostVaults.size();
      view.selected = activeHost;
      view.footer = vaultNotice;
      for (size_t i = 0; i < list(); ++i) {
        const auto index = shell.first(orientation) + i;
        auto& label = hostRows[index];
        const auto state = index == activeHost && configured ? pocket::tr("Текущий") :
                           (hostVaults[index].exists() ? pocket::tr("Сохранён") : pocket::tr("Свободный"));
        std::snprintf(label.data(), label.size(), pocket::tr("Компьютер %u · %s"), unsigned(index + 1), state);
        addRow(label.data());
      }
#endif
      break;
    case ShellScreen::system: {
      view.subtitle = abi;
      std::snprintf(hardware, sizeof(hardware), pocket::tr("Чип: %s"), ESP.getChipModel());
      std::snprintf(storageLine, sizeof(storageLine), pocket::tr("Flash %u МБ · PSRAM %u МБ"),
                    unsigned(ESP.getFlashChipSize() / 1048576), unsigned(ESP.getPsramSize() / 1048576));
      if (battery.percent) std::snprintf(powerLine, sizeof(powerLine), pocket::tr("Заряд: %u%%"), unsigned(*battery.percent));
      else std::snprintf(powerLine, sizeof(powerLine), pocket::tr("Заряд: —"));
      const auto clock = clockText(shellClockMinute);
      if (shellClockMinute >= 0) {
        std::snprintf(uptime, sizeof(uptime), pocket::tr("%s · %u мин работы"), clock.data(), unsigned(now / 60000));
      } else {
        std::snprintf(uptime, sizeof(uptime), pocket::tr("Время работы: %u мин"), unsigned(now / 60000));
      }
      addRow(hardware);
      addRow(storageLine);
      addRow(powerLine);
      addRow(uptime);
      addRow(usbConnected ? pocket::tr("USB подключён") : pocket::tr("USB отключён"));
      view.primary = pocket::tr("Перезапустить");
      if (systemClockAvailable()) view.secondary = pocket::tr("Часы UTC");
      break;
    }
    case ShellScreen::updates:
#ifdef POCKET32_WIFI_TRIAL
      view = trialReport.screen();
#elif defined(POCKET32_WIFI)
      std::snprintf(releaseLine, sizeof(releaseLine), pocket::tr("Установлена сборка %u"), unsigned(installedUpdateRelease()));
      view.subtitle = releaseLine;
      if (!hasUpdateTrust()) {
        addRow(pocket::tr("Ключ обновлений не задан"));
        addRow(pocket::tr("Инструкция: firmware/README.md"));
        break;
      }
      std::snprintf(candidateLine, sizeof(candidateLine), pocket::tr("Проверена сборка %u"), unsigned(updateResult.info.release));
      switch (updateScreen) {
        case UpdateScreen::idle:
          addRow(pocket::tr("Пакет с microSD или Bridge"));
          view.primary = pocket::tr("Проверить microSD");
          break;
        case UpdateScreen::checking: addRow(pocket::tr("Проверяем подпись и образ…")); break;
        case UpdateScreen::downloading: {
          const auto state = session.networkUpdate().state();
          if (state == NetworkUpdateState::offered) addRow(pocket::tr("Проверяем подпись…"));
          else if (state == NetworkUpdateState::receiving) {
            std::snprintf(downloadLine, sizeof(downloadLine), pocket::tr("Загружено %u%%"), unsigned(downloadPercent()));
            addRow(downloadLine);
          } else addRow(pocket::tr("Запрашиваем пакет у Bridge…"));
          view.primary = pocket::tr("Отменить загрузку");
          break;
        }
        case UpdateScreen::verifying: addRow(pocket::tr("Проверяем загруженный образ…")); break;
        case UpdateScreen::ready:
          addRow(candidateLine);
          view.primary = pocket::tr("Установить");
          break;
        case UpdateScreen::confirmation:
          addRow(candidateLine);
          addRow(pocket::tr("Записать в неактивный слот?"));
          view.primary = pocket::tr("Подтвердить установку");
          break;
        case UpdateScreen::writing: addRow(pocket::tr("Подготавливаем неактивный слот…")); break;
        case UpdateScreen::staged:
          addRow(pocket::tr("Новый слот готов"));
          view.primary = pocket::tr("Перезапустить");
          break;
        case UpdateScreen::restarting: addRow(pocket::tr("Перезапуск…")); break;
        case UpdateScreen::failed:
          addRow(updateMessage(updateResult.status));
          view.primary = pocket::tr("Проверить microSD");
          break;
      }
      if (networkUpdateButton()) view.secondary = pocket::tr("Скачать с Bridge");
#else
      view.subtitle = abi;
      addRow(pocket::tr("Обновление с microSD — в сетевой сборке"));
      addRow(pocket::tr("Инструкция: firmware/README.md"));
#endif
      break;
    default:
      break;
  }
  renderShell(*frame, orientation, shell, view);
}

bool readyToDraw(uint32_t now, uint32_t interval = interactionInterval) {
  refresh.configure(interval, einkSettings.fullAfter);
  return refresh.ready(now) && board.ready();
}

void presentFrame(uint32_t now) {
  Rect area{0, 0, panelWidth, panelHeight};
  unsigned changedPixels = panelWidth * panelHeight;
  if (!firstFrame && submitted) area = frame->changedRegion(*submitted, &changedPixels);
  const auto mode = refresh.next(area, now, forceClear, !area.empty() && board.acceptsWindows());
  if (mode == RefreshKind::none) return;
  board.present(*frame, mode, area);
  refresh.presented(mode, millis(), changedPixels);
  if (submitted) *submitted = *frame;
  firstFrame = forceClear = false;
#ifdef POCKET32_WIFI
  updateBootDisplayed = true;
#endif
}

}  // namespace

void setup() {
#ifdef POCKET32_WIFI
  Serial.setRxBufferSize(2048);
#endif
  Serial.begin(115200);
  const std::string_view json(reinterpret_cast<const char*>(defaultProfile), sizeof(defaultProfile));
  const auto status = profile.load(json, true);
  if (status != ProfileError::none) {
    Serial.printf("Built-in profile rejected: %u\n", unsigned(status));
#ifdef POCKET32_WIFI
    confirmUpdateBoot(false);
#endif
    return;
  }
  if (!board.begin()) {
    Serial.println("Display buffer or geometry unavailable");
#ifdef POCKET32_WIFI
    confirmUpdateBoot(false);
#endif
    return;
  }
  safeBoot = safeBootRequested([] { return millis(); }, [] { return board.recoveryKeyHeld(); },
                               [](uint32_t ms) { delay(ms); });
  if (safeBoot) {
    shell.open(ShellScreen::recovery);
    Serial.println("Pocket32 safe mode: built-in profile, no microSD or Wi-Fi");
  }
  board.beginSettingsHardware();
  void* memory = allocate(nullptr, sizeof(MonoFrame));
  if (!memory) {
    Serial.println("Frame allocation failed");
#ifdef POCKET32_WIFI
    if (!safeBoot) confirmUpdateBoot(false);
#endif
    return;
  }
  frame = new (memory) MonoFrame;
  if (void* secondFrame = allocate(nullptr, sizeof(MonoFrame))) {
    submitted = new (secondFrame) MonoFrame;
  } else {
    Serial.println("Display baseline allocation failed");
  }
  imageScratch = static_cast<uint8_t*>(allocate(nullptr, maxImageBytes));
#ifdef POCKET32_WIFI
  if (!safeBoot) {
#ifdef POCKET32_WIFI_TRIAL
    trialReport = trial::inspectAndBackup();
    shell.open(ShellScreen::updates);
#endif
    if (storage.begin()) {
      auto pack = SdMan.open("/P32EN.TXT", O_RDONLY);
      if (pack && pack.size() && pack.size() <= Language::limit) {
        const size_t size = pack.size();
        auto bytes = static_cast<char*>(heap_caps_malloc(size, external));
        if (bytes && (pack.read(bytes, size) != int(size) || !language.load(bytes, size)))
          heap_caps_free(bytes);
      }
      if (pack) pack.close();
      einkSettings = storage.loadEink();
      powerSettings = storage.loadPower();
      for (size_t i = 0; i < hostVaults.size(); ++i) hostVaults[i].mount(i);
      wifi.useVault(activeVault());
      profileCacheBytes = static_cast<char*>(heap_caps_malloc(ProfileCache::bufferSize, external));
      if (profileCacheBytes) session.useSleepImage(sleepImage.emplace(storage, profileCacheBytes));
      loadHostProfiles();
    }
    session.setEinkSettings(einkSettings);
    session.setPowerSettings(powerSettings);
    Serial.println("Pocket32 LAN ready for local USB configuration");
  }
#endif
  power.configure(powerSettings, millis());
  power.wake(millis());
  Serial.printf("Pocket32 profile %.*s, %u pages, offline\n",
                int(profile.id().size()), profile.id().data(), unsigned(profile.pageCount()));
}

void loop() {
  if (!frame) {
    delay(100);
    return;
  }
#ifdef POCKET32_WIFI
  if (!safeBoot && !updateBootConfirmed && updateBootDisplayed && board.ready()) {
    updateBootConfirmed = true;
    confirmUpdateBoot(true);
  }
  const bool wasConfigured = wifi.configured();
  if (!safeBoot && !power.sleeping()) wifi.pollConsole(syncDeviceClock);
  const bool pairingAvailable = !safeBoot && wifi.configured();
  if (wasConfigured != pairingAvailable) {
    if (pairingAvailable) vaultNotice = {};
    shellDirty = settingsDirty = true;
  }
#else
  constexpr bool pairingAvailable = false;
#endif
  const auto input = board.pollInput();
  const uint32_t now = millis();
  const bool usbConnected = static_cast<bool>(Serial);
  const bool panelReadyForInput = controlsSuppressed && !input.touchDown && board.ready();
  bool onlineForSleep = false;
  bool activity = usbConnected || input.touchDown || input.panel ||
                  std::any_of(input.down.begin(), input.down.end(), [](bool pressed) { return pressed; });
#ifdef POCKET32_WIFI
  std::unique_lock lock(profileMutex);
  onlineForSleep = session.link() == DeviceLink::online;
  if (const auto next = session.takePowerSettings()) {
    if (savePower(*next) && powerDraft) {
      powerDraft = powerSettings;
      powerSaveError = false;
      settingsDirty = true;
    }
    activity = true;
  }
  activity = activity || updateBusy() || session.activatingProfile() ||
             (vaultJobHost && hostVaults[*vaultJobHost].jobState() == VaultJobState::working) ||
             session.actionState() == ActionState::running || session.actionState() == ActionState::pending;
#endif
  const auto powerTransition = power.update(now, input.down[powerButton], activity, onlineForSleep,
                                            board.charging().value_or(false));
  if (powerTransition == PowerTransition::sleep || power.sleeping()) {
    if (powerTransition == PowerTransition::sleep) {
      showSettings(false);
      board.setFrontlight(0, quickSettings.warmth());
#ifdef POCKET32_WIFI
      if (!sleepImage || !sleepImage->render(*frame))
#endif
        renderSleepScreen(*frame, profile.orientation());
      sleepFrameSent = false;
      lightSleepAvailable = true;
#ifdef POCKET32_WIFI
      if (!safeBoot) {
        abandonUpdate();
        wifi.setSuspended(true);
      }
#endif
    }
    bool radioOff = true;
#ifdef POCKET32_WIFI
    radioOff = wifi.radioOff();
    lock.unlock();
#endif
    if (board.ready()) {
      if (!sleepFrameSent) {
        board.present(*frame, RefreshKind::full, {});
        refresh.presented(RefreshKind::full, millis());
        if (submitted) *submitted = *frame;
        firstFrame = forceClear = false;
        sleepFrameSent = true;
      } else if (radioOff && lightSleepAvailable && !usbConnected) {
        const auto wake = board.lightSleep();
        lightSleepAvailable = wake != SleepWake::unavailable;
        if (wake == SleepWake::power) {
#ifdef POCKET32_WIFI
          const std::lock_guard resumeLock(profileMutex);
#endif
          power.wake(millis());
          resumeProfile();
        }
      }
    }
    delay(10);
    return;
  }
  if (powerTransition == PowerTransition::wake) resumeProfile();
  if (powerTransition == PowerTransition::settings) showSettings(!settingsOpen);

#ifdef POCKET32_WIFI
  finishVaultJob();
  if (const auto next = session.takeEinkSettings()) {
    if (saveEink(*next) && einkDraft) {
      einkDraft = einkSettings;
      einkSaveError = false;
      settingsDirty = true;
    }
  }
  if (session.takeEinkClear()) {
    forceClear = true;
    if (settingsOpen) settingsDirty = true;
    else if (shell.system()) shellDirty = true;
    else pageChanged = true;
  }
  session.updateTelemetryAge(now);
  if (observedProfile != session.profileChanges()) {
    observedProfile = session.profileChanges();
    profileSource = ProfileSource::bridge;
    temporaryProfile = false;
    shellDirty = true;
    currentPage = profile.id() == lastProfileId.data() ? profile.pageIndex(lastPageId.data()).value_or(0) : 0;
    displayedPage = currentPage;
    pageChanged = true;
    controlsSuppressed = true;
    if (settingsOpen) settingsDirty = true;
  }
  if (shellProfileCatalog != session.profileCatalogChanges()) {
    shellProfileCatalog = session.profileCatalogChanges();
    if (shell.screen() == ShellScreen::profiles) {
      shell.open(ShellScreen::profiles);
      shellDirty = controlsSuppressed = true;
    }
  }
  if (shellActivation != session.profileActivation()) {
    shellActivation = session.profileActivation();
    if (shell.screen() == ShellScreen::profiles) {
      if (shellActivation == ProfileActivationState::applied) openShell(ShellScreen::dashboards);
      else if (shellActivation == ProfileActivationState::failed || shellActivation == ProfileActivationState::interrupted) {
        profileSelectionNotice = shellActivation == ProfileActivationState::failed
            ? pocket::tr("Профиль не переключился") : pocket::tr("Связь прервана при переключении");
        shellDirty = controlsSuppressed = true;
      }
    }
  }
  const bool wifiConnected = wifi.wifiConnected();
  if (shellWifiConnected != wifiConnected || shellLink != session.link() || shellAction != session.actionState() ||
      shellLaunchers != session.launcherChanges()) {
    if (!settingsOpen && ((shellLaunchers != session.launcherChanges() && launcherSectionForScreen()) ||
        (shellLink != session.link() && (shell.screen() == ShellScreen::updates ||
                                         shell.screen() == ShellScreen::profiles)))) controlsSuppressed = true;
    if (shellWifiConnected != wifiConnected || shellLink != session.link() || shellAction != session.actionState()) dashboardStatusDirty = true;
    shellLink = session.link();
    shellWifiConnected = wifiConnected;
    shellAction = session.actionState();
    shellLaunchers = session.launcherChanges();
    shellDirty = true;
  }
#endif
  if (controlsSuppressed) {
    for (size_t i = 0; i < buttons.size(); ++i) buttons[i].discard(input.down[i]);
    bool waitingForFrame = settingsDirty;
    if (!settingsOpen && shell.system()) waitingForFrame = shellDirty;
    else if (!settingsOpen) waitingForFrame = pageChanged;
    if (!waitingForFrame && panelReadyForInput) controlsSuppressed = false;
  } else if (settingsOpen) {
    constexpr auto home = static_cast<size_t>(Button::home);
    const auto events = buttons[home].update(input.down[home], now);
    if (events.first != Gesture::none || events.second != Gesture::none) {
#ifdef POCKET32_WIFI
      if (editorScreen != EditorScreen::none) closeEditor();
      else
#endif
        showSettings(false);
    } else if (input.panel && !input.panel->swipe) {
      const auto orientation = profile.orientation();
      const auto point = fromNative(input.panel->last, orientation);
      if (powerDraft) editPower(orientation, point);
      else if (einkDraft) editEink(orientation, point);
#ifdef POCKET32_WIFI
      else if (editorScreen != EditorScreen::none) pressEditorKey(keyboardTap(orientation, editorKeyboard().page(), point));
#endif
      else adjustSettings(settingsTap(orientation, point, pairingAvailable));
    }
  } else if (shell.system()) {
    for (size_t i = 0; i < buttons.size() && !controlsSuppressed; ++i) {
      const auto events = buttons[i].update(input.down[i], now);
      shellButton(static_cast<Button>(i), events.first);
      if (!controlsSuppressed) shellButton(static_cast<Button>(i), events.second);
    }
    if (input.panel && !controlsSuppressed) shellTouch(*input.panel, pairingAvailable);
  } else {
    for (size_t i = 0; i < buttons.size() && !controlsSuppressed; ++i) {
      const auto events = buttons[i].update(input.down[i], now);
      const auto key = static_cast<Button>(i);
      for (const auto gesture : {events.first, events.second}) {
        if (key == Button::home && gesture == Gesture::shortPress && !profile.overridesHomePress()) {
          openShell(ShellScreen::home);
          break;
        }
        const auto binding = profile.button(currentPage, key, gesture);
        if (key == Button::home && gesture == Gesture::longPress && !binding.page && binding.action.empty()) {
          showSettings(true);
          break;
        }
        apply(binding);
        if (controlsSuppressed) break;
      }
    }
    if (input.panel && !controlsSuppressed) {
      const auto start = fromNative(input.panel->first, profile.orientation());
      const auto end = fromNative(input.panel->last, profile.orientation());
      const bool goHome = input.panel->swipe ? start.y < 72 && shellSwipe(start, end) < 0
                                           : shellContains(profileHomeButton(profile, currentPage), end);
      if (goHome) openShell(ShellScreen::home);
      else apply(input.panel->swipe ? profile.swipe(currentPage, start, end) : profile.tap(currentPage, end));
    }
  }
  if (settingsOpen) {
    const auto orientation = profile.orientation();
#ifdef POCKET32_WIFI
    const bool editingText = editorScreen != EditorScreen::none;
    lock.unlock();
#else
    constexpr bool editingText = false;
#endif
    if (!editingText && (batteryPending || now - batterySampleAt >= 30000)) {
      const auto reading = board.battery();
      if (reading.percent != battery.percent || reading.charging != battery.charging) settingsDirty = true;
      battery = reading;
      batteryPending = false;
      batterySampleAt = now;
    }
    if (settingsDirty && readyToDraw(now)) {
#ifdef POCKET32_WIFI
      if (editingText) renderKeyboard(*frame, orientation, editorKeyboard(), editorPrompt());
      else
#endif
        renderQuickSettings(*frame, orientation, quickSettings, battery, pairingAvailable,
                            einkDraft ? &*einkDraft : nullptr, powerDraft ? powerSaveError : einkSaveError,
                            powerDraft ? &*powerDraft : nullptr);
      presentFrame(now);
      settingsDirty = false;
    }
    delay(10);
    return;
  }
  if (shell.system()) {
    if (shell.screen() == ShellScreen::system) {
      const auto minute = deviceClockMinute(now);
      if (shellMinute != now / 60000 || shellClockMinute != minute || shellUSB != usbConnected) shellDirty = true;
      shellMinute = now / 60000;
      shellClockMinute = minute;
      shellUSB = usbConnected;
      if (batteryPending || now - batterySampleAt >= 30000) {
#ifdef POCKET32_WIFI
        lock.unlock();
#endif
        const auto reading = board.battery();
#ifdef POCKET32_WIFI
        lock.lock();
#endif
        if (reading.percent != battery.percent) shellDirty = true;
        battery = reading;
        batteryPending = false;
        batterySampleAt = now;
      }
    }
#ifdef POCKET32_WIFI
    if (shell.screen() == ShellScreen::updates) {
      if (updateScreen == UpdateScreen::downloading) advanceNetworkUpdate(lock);
      if (updateLocalWork() && !shellDirty && board.ready()) {
        lock.unlock();
        runUpdate();
        delay(10);
        return;
      }
    }
#endif
    const bool draw = shellDirty && readyToDraw(now);
    if (draw) drawSystemShell(now, pairingAvailable, usbConnected);
#ifdef POCKET32_WIFI
    lock.unlock();
#endif
    if (draw) {
      presentFrame(now);
      shellDirty = false;
    }
    delay(10);
    return;
  }
  if (batteryPending || now - batterySampleAt >= 30000) {
#ifdef POCKET32_WIFI
    lock.unlock();
#endif
    const auto reading = board.battery();
#ifdef POCKET32_WIFI
    lock.lock();
#endif
    if (reading.percent != battery.percent || reading.charging != battery.charging)
      dashboardBatteryDirty = true;
    battery = reading;
    batteryPending = false;
    batterySampleAt = now;
  }
  if (pageChanged) dashboardShowsClock = pageShowsClock();
  int minute = dashboardShowsClock ? deviceClockMinute(now) : -1;
  int zoneMinutes = 0;
#ifdef POCKET32_WIFI
  if (minute >= 0 && profile.page(currentPage).value_or(PageView{}).modern) {
    zoneMinutes = session.readings().utcOffsetMinutes;
    minute = (minute + zoneMinutes + 1440) % 1440;
  }
#endif
  const auto clock = clockText(minute);
  bool interactive = pageChanged || dashboardBatteryDirty || forceClear || minute != lastMinute;
  bool pending = interactive;
#ifdef POCKET32_WIFI
  interactive = interactive || dashboardStatusDirty || lastStale != session.readings().stale;
  pending = interactive || observedChanges != session.changes();
#endif
  pending = pending || (deferredInterval && now - deferredAt >= deferredInterval);
  const uint32_t interval = interactive
                                ? interactionInterval
                                : (einkSettings.intervalMs ? einkSettings.intervalMs : uint32_t(profile.refreshMs()));
  bool rendered = false;
  if (pending && readyToDraw(now, interval)) {
#ifdef POCKET32_WIFI
    auto readings = session.readings();
    readings.notice = actionNotice();
    if (pairingAvailable && session.link() == DeviceLink::needsPairing) readings.notice = pocket::tr("Введите код Bridge");
    if (temporaryProfile && !readings.online) readings.notice = pocket::tr("Выбор до перезапуска");
    observedChanges = session.changes();
    dashboardStatusDirty = false;
    lastStale = readings.stale;
#else
    ScreenReadings readings{};
#endif
    readings.battery = battery;
    readings.localTime = clock.data();
    readings.now = now;
    readings.incremental = !interactive;
    deferredAt = now;
    deferredInterval = 0;
    readings.nextRefresh = &deferredInterval;
#ifdef POCKET32_WIFI
    readings.wifi = wifi.wifiConnected();
#endif
    if (pageShowsClock()) {
      auto epoch = std::time(nullptr);
      if (!validRtcEpoch(epoch)) epoch = board.rtcTime().value_or(0);
      std::tm date{};
      if (validRtcEpoch(epoch)) epoch += zoneMinutes * 60;
      if (validRtcEpoch(epoch) && gmtime_r(&epoch, &date)) {
        readings.weekday=date.tm_wday; readings.month=date.tm_mon+1; readings.day=date.tm_mday;
      }
    }
    if (safeBoot) readings.notice = pocket::tr("Безопасный режим");
    rendered = renderProfile(*frame, profile, currentPage, readings, imageScratch, imageScratch ? maxImageBytes : 0, true);
    if (rendered) {
      dashboardBatteryDirty = false;
      displayedPage = currentPage;
#ifdef POCKET32_WIFI
      const auto profileId = profile.id();
      const auto page = profile.page(currentPage);
      lastProfileId.fill('\0');
      lastPageId.fill('\0');
      std::copy(profileId.begin(), profileId.end(), lastProfileId.begin());
      if (page) std::copy(page->id.begin(), page->id.end(), lastPageId.begin());
#endif
    } else {
      Serial.println("Profile page could not be rendered");
      currentPage = displayedPage;
      dashboardShowsClock = pageShowsClock();
      forceClear = false;
    }
    pageChanged = false;
    lastMinute = minute;
  }
#ifdef POCKET32_WIFI
  lock.unlock();
#endif
  if (rendered) presentFrame(now);
  delay(10);
}
