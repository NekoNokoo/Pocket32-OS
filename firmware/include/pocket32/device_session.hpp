#pragma once

#include <ctime>
#include <pocket32/eink_settings.hpp>

#include <pocket32/profile_screen.hpp>
#include <pocket32/network_update.hpp>

namespace pocket {

inline constexpr size_t maxWireBytes = 96 * 1024;

enum class DeviceLink { offline, waitingHello, authenticating, syncing, online, needsPairing };
enum class ActionState { idle, pending, running, completed, failed, interrupted };
enum class ProfileActivationState { idle, pending, applying, applied, failed, interrupted };
enum class LauncherSection { applications, media };

struct LauncherView {
  std::string_view id;
  std::string_view label;
};

struct AvailableProfile {
  std::string_view id;
  std::string_view title;
};

struct DevicePacket {
  std::array<char, 320> text{};
  size_t length = 0;
};

class SleepImage;

class DeviceSession {
 public:
  DeviceSession(Profile& profile, uint32_t bootId, UpdateAllocator updater = {})
      : profile_(profile), bootId_(bootId), networkUpdate_(updater) {}
  ~DeviceSession();
  DeviceSession(const DeviceSession&) = delete;
  DeviceSession& operator=(const DeviceSession&) = delete;

  void useSleepImage(SleepImage& image) { sleepImage_ = &image; }
  void setPowerSettings(PowerSettings value, bool ok = true);
  std::optional<PowerSettings> takePowerSettings();
  void setEinkSettings(EinkSettings value, bool ok = true);
  std::optional<EinkSettings> takeEinkSettings();
  bool takeEinkClear();
  bool pairingCode(std::string_view code);
  bool restoreToken(std::string_view token);
  void resetHost();
  std::string_view deviceToken() const { return token_.data(); }
  bool canConnect() const;
  void connected(uint32_t now);
  void disconnected();
  bool receive(std::string_view json, uint32_t now);
  void updateTelemetryAge(uint32_t now);
  bool timedOut(uint32_t now) const;
  DevicePacket next(uint32_t now, std::time_t utc);
  bool action(std::string_view id);
  bool beginProfileActivation(std::string_view id);
  bool activatingProfile() const;
  ProfileActivationState profileActivation() const { return profileActivation_; }
  uint32_t profileCatalogChanges() const { return profileCatalogChanges_; }
  size_t availableProfileCount() const;
  std::optional<AvailableProfile> availableProfile(size_t index) const;
  bool beginUpdate(uint32_t current);
  bool acceptUpdate(const NetworkUpdateOffer& offer);
  void cancelUpdate();
  UpdateMemory takeUpdate() { return networkUpdate_.take(); }
  const NetworkUpdate& networkUpdate() const { return networkUpdate_; }

  DeviceLink link() const { return link_; }
  ActionState actionState() const { return actionState_; }
  const Profile& profile() const { return profile_; }
  const ScreenReadings& readings() const { return readings_; }
  uint32_t changes() const { return changes_; }
  uint32_t profileChanges() const { return profileChanges_; }
  uint32_t launcherChanges() const { return launcherChanges_; }
  size_t launcherCount(LauncherSection section) const;
  std::optional<LauncherView> launcher(LauncherSection section, size_t index) const;

 private:
  using Request = std::array<char, 36>;
  Request request();
  void authRejected();
  bool profileSnapshot(yyjson_doc* document, uint32_t now);
  void clearLaunchers();
  void clearProfileCatalog();
  void finishProfileActivation(ProfileActivationState state);

  Profile& profile_;
  const uint32_t bootId_;
  uint32_t sequence_ = 0;
  DeviceLink link_ = DeviceLink::offline;
  ActionState actionState_ = ActionState::idle;
  std::array<char, 13> code_{};
  std::array<char, 65> token_{};
  std::array<char, 33> actionEpoch_{};
  std::array<char, 65> action_{};
  Request authRequest_{};
  Request heartbeat_{};
  Request actionRequest_{};
  Request updateRequest_{};
  Request profileRequest_{};
  std::array<char, 65> selectedProfile_{};
  uint32_t phaseAt_ = 0;
  uint32_t heartbeatAt_ = 0;
  uint32_t lastTelemetryAt_ = 0;
  uint32_t actionAt_ = 0;
  uint32_t updateSentAt_ = 0;
  uint32_t profileRequestAt_ = 0;
  bool sampleThisSession_ = false;
  uint64_t profileExpectedRevision_ = 0;
  uint32_t changes_ = 0;
  uint32_t profileChanges_ = 0;
  uint32_t launcherChanges_ = 0;
  yyjson_doc* launcherDocument_ = nullptr;
  yyjson_doc* profileCatalogDocument_ = nullptr;
  ProfileActivationState profileActivation_ = ProfileActivationState::idle;
  uint32_t profileCatalogChanges_ = 0;
  uint64_t revision_ = 0;
  std::optional<EinkSettings> einkCurrent_, einkPending_;
  enum class EinkCommand { idle, save, applying, clear, success, failure };
  EinkCommand einkCommand_ = EinkCommand::idle;
  std::array<char, 25> einkId_{};
  bool einkAnnounced_ = false;
  std::optional<PowerSettings> powerCurrent_, powerPending_;
  std::array<char, 25> powerId_{};
  bool powerAnnounced_ = false;
  std::optional<bool> powerResult_;
  SleepImage* sleepImage_ = nullptr;
  bool sleepReady_ = false;
  bool sleepSaved_ = false;
  std::array<char, 65> sleepRequest_{};
  bool helloSeen_ = false;
  std::array<LogicalCPUReading, 512> logicalCPUs_{};
  ScreenReadings readings_;
  MediaReading media_{};
  History history_{};
  uint32_t historyAt_=0;
  NetworkUpdate networkUpdate_;
  bool updateSent_ = false;
};

}  // namespace pocket
