#include <pocket32/profile_cache.hpp>
#include <pocket32/offline_profiles.hpp>

#include <cstdlib>
#include <fstream>
#include <iostream>
#include <iterator>
#include <string>

using namespace pocket;

namespace {
void check(bool ok, const char* message) {
  if (!ok) {
    std::cerr << message << '\n';
    std::exit(1);
  }
}

struct Slots final : ProfileCacheStorage {
  std::array<std::string, 2 + 2 * maxOfflineProfiles> files;
  size_t writes = 0;
  size_t activeReads = 0;
  size_t lastWritten = 0;
  bool interrupt = false;
  bool damageWrite = false;
  bool activeReadFailure = false;
  bool archiveReadFailure = false;
  bool archiveWriteFailure = false;

  std::optional<size_t> read(size_t slot, char* data, size_t capacity) override {
    if (slot < 2) ++activeReads;
    if (activeReadFailure && slot < 2) return std::nullopt;
    if (archiveReadFailure && slot >= 2) return std::nullopt;
    if (files[slot].empty()) return std::nullopt;
    if (files[slot].size() > capacity) return capacity + 1;
    return files[slot].copy(data, capacity);
  }

  bool write(size_t slot, std::string_view header, std::string_view json, ProfileSlotWrite mode) override {
    if (archiveWriteFailure && slot >= 2) return false;
    if (mode == ProfileSlotWrite::create && !files[slot].empty()) return false;
    ++writes;
    lastWritten = slot;
    files[slot].assign(header);
    files[slot].append(interrupt ? json.substr(0, json.size() / 2) : json);
    if (damageWrite) files[slot].back() ^= 1;
    return !interrupt;
  }
};

std::string retitle(std::string json, std::string_view replacement) {
  const auto start = json.find("\"title\"");
  const auto opening = json.find('"', json.find(':', start));
  const auto closing = json.find('"', opening + 1);
  json.replace(opening + 1, closing - opening - 1, replacement);
  return json;
}
std::string profileWithID(std::string json, std::string_view id, std::string_view title) {
  const auto start = json.find(R"("desk")");
  check(start != json.npos, "base fixture has an id");
  json.replace(start + 1, 4, id);
  return retitle(std::move(json), title);
}

void offlineLibrary(const std::string& json) {
  Slots sd;
  std::array<char, ProfileCache::bufferSize> scratch{};
  Profile active;
  ProfileCache latest(sd, scratch.data());
  latest.load(active);
  OfflineProfiles library(sd, scratch.data());
  library.scan();
  check(library.count() == 0, "empty archive");
  check(active.load(json) == ProfileError::none && latest.save(active) && library.save(active), "store the first layout");
  const auto game = profileWithID(json, "games", "Games");
  check(active.load(game) == ProfileError::none && latest.save(active) && library.save(active), "store a second layout separately");
  const auto writes = sd.writes;
  check(library.save(active) && sd.writes == writes, "an identical snapshot does not write");

  OfflineProfiles reboot(sd, scratch.data());
  reboot.scan();
  check(reboot.count() == 2 && reboot.profile(0)->id == "games", "restore the newest saved layouts first");
  check(reboot.select(active, "desk", latest) == OfflineSelection::saved, "select another layout without a host");
  Profile restored;
  ProfileCache afterRestart(sd, scratch.data());
  check(afterRestart.load(restored) && restored.id() == "desk", "selection persists through restart");
  sd.interrupt = true;
  check(reboot.select(active, "games", afterRestart) == OfflineSelection::temporary && active.id() == "games",
        "an unwritable card permits a temporary selection");
  sd.interrupt = false;
  check(afterRestart.load(restored) && restored.id() == "desk", "failed persistence keeps the prior boot layout");

  check(active.load(retitle(game, "Games updated")) == ProfileError::none && reboot.save(active), "refresh one profile");
  sd.files[sd.lastWritten].back() ^= 1;
  OfflineProfiles afterDamage(sd, scratch.data());
  afterDamage.scan();
  check(afterDamage.select(active, "games", afterRestart) == OfflineSelection::saved && active.title() == "Games",
        "damaged current copy falls back per profile");
  check(afterDamage.select(active, "missing", afterRestart) == OfflineSelection::missing && active.id() == "games",
        "a failed choice preserves the active profile");

  for (size_t i = 0; i < maxOfflineProfiles - 1; ++i) {
    const auto id = "extra-" + std::to_string(i);
    check(active.load(profileWithID(json, id, id)) == ProfileError::none && afterDamage.save(active), "fill archive");
  }
  check(afterDamage.count() == maxOfflineProfiles &&
        afterDamage.select(active, "desk", afterRestart) == OfflineSelection::missing, "evict the oldest archived snapshot");
  check(afterDamage.profile(0)->id == "extra-14", "retain the newest snapshots");
  sd.files[sd.lastWritten].back() ^= 1;
  check(active.load(game) == ProfileError::none &&
        afterDamage.select(active, "extra-14", afterRestart) == OfflineSelection::missing && active.id() == "games",
        "a damaged replacement cannot silently select the evicted profile from its other slot");
  OfflineProfiles recovered(sd, scratch.data());
  recovered.scan();
  check(recovered.contains("desk") && !recovered.contains("extra-14"), "a restart lists the intact backup from that bank");

}

void repairDamagedActiveSlot(const std::string& json) {
  Slots sd;
  std::array<char, ProfileCache::bufferSize> scratch{};
  Profile active;
  ProfileCache live(sd, scratch.data());
  check(!live.load(active), "initialize empty profile cache");
  check(active.load(json) == ProfileError::none && live.save(active), "create the first boot layout");
  const auto fallbackSlot = sd.lastWritten;
  check(active.load(retitle(json, "Published")) == ProfileError::none && live.save(active), "create the second boot layout");
  const auto damagedSlot = sd.lastWritten;
  const auto lastGeneration = live.generation();
  const auto fallbackBytes = sd.files[fallbackSlot];
  sd.files[damagedSlot].back() ^= 1;
  check(active.load(retitle(json, "New layout")) == ProfileError::none, "prepare a new layout while still running");
  sd.interrupt = true;
  check(!live.save(active) && sd.lastWritten == damagedSlot && sd.files[fallbackSlot] == fallbackBytes,
        "a failed repair only changes the damaged slot");
  sd.interrupt = false;
  check(live.save(active) && sd.lastWritten == damagedSlot && live.generation() > lastGeneration,
        "repair the damaged active slot without a reboot");
  check(sd.files[fallbackSlot] == fallbackBytes, "the only intact backup survives repair");
  Profile restored;
  ProfileCache reboot(sd, scratch.data());
  check(reboot.load(restored) && restored.title() == "New layout", "boot reads the repaired slot");

  sd.files[damagedSlot].back() ^= 1;
  sd.files[fallbackSlot].back() ^= 1;
  const auto writes = sd.writes;
  check(!live.save(active) && sd.writes == writes, "unreadable copies are preserved when no fallback can be verified");
}

void preserveUnreadableArchive(const std::string& json) {
  Slots sd;
  std::array<char, ProfileCache::bufferSize> scratch{};
  Profile active;
  OfflineProfiles archive(sd, scratch.data());
  check(active.load(json) == ProfileError::none && archive.save(active), "write the first archived layout");
  check(active.load(retitle(json, "Updated")) == ProfileError::none && archive.save(active), "write the second archived layout");
  const auto files = sd.files;
  const auto writes = sd.writes;
  check(active.load(retitle(json, "Replacement")) == ProfileError::none, "prepare an updated archive entry");
  sd.archiveReadFailure = true;
  sd.interrupt = true;
  check(!archive.save(active) && sd.writes == writes && sd.files == files,
        "do not write into an occupied archive bank until a copy can be read");
  check(archive.count() == 1 && archive.profile(0)->title == "Updated", "preserve the archive index after a failed read");
  sd.archiveReadFailure = false;
  sd.interrupt = false;
  check(archive.save(active) && archive.profile(0)->title == "Replacement", "save again when the archive can be read");
  OfflineProfiles reboot(sd, scratch.data());
  reboot.scan();
  check(reboot.count() == 1 && reboot.profile(0)->title == "Replacement", "boot recovers the updated archive entry");
}

void recoverUnindexedArchive(const std::string& json) {
  Slots sd;
  std::array<char, ProfileCache::bufferSize> scratch{};
  Profile active;
  OfflineProfiles first(sd, scratch.data());
  check(active.load(json) == ProfileError::none && first.save(active), "archive a desktop profile");
  check(active.load(profileWithID(json, "games", "Games")) == ProfileError::none && first.save(active),
        "archive a game profile");
  const auto files = sd.files;

  sd.archiveReadFailure = true;
  OfflineProfiles recovered(sd, scratch.data());
  recovered.scan();
  check(recovered.count() == 0, "archive scan runs while existing profiles are unreadable");
  sd.archiveReadFailure = false;
  check(active.load(profileWithID(json, "incoming", "Incoming")) == ProfileError::none && recovered.save(active),
        "save a different profile after microSD reads recover");
  check(recovered.count() == 3 && recovered.profile(0)->id == "incoming" &&
        recovered.contains("desk") && recovered.contains("games"),
        "discover existing layouts before allocating an unindexed bank");
  for (size_t i = 2; i < 6; ++i) {
    check(sd.files[i] == files[i], "allocating a free bank leaves both existing pairs untouched");
  }
  OfflineProfiles reboot(sd, scratch.data());
  reboot.scan();
  check(reboot.count() == 3 && reboot.profile(0)->id == "incoming" &&
        reboot.contains("desk") && reboot.contains("games"), "all three layouts remain archived after restart");

  for (size_t i = 3; i < maxOfflineProfiles; ++i) {
    const auto id = "extra-" + std::to_string(i);
    check(active.load(profileWithID(json, id, id)) == ProfileError::none && reboot.save(active), "fill every archive bank");
  }
  sd.archiveReadFailure = true;
  OfflineProfiles full(sd, scratch.data());
  full.scan();
  sd.archiveReadFailure = false;
  check(active.load(profileWithID(json, "newest", "Newest")) == ProfileError::none && full.save(active),
        "save a new layout after a full archive becomes readable");
  check(full.count() == maxOfflineProfiles && full.profile(0)->id == "newest" && !full.contains("desk") &&
        full.contains("games") && full.contains("incoming"),
        "consider every rediscovered bank before evicting the oldest layout");
}

void preserveUnreadableAtBoot(const std::string& json) {
  Slots sd;
  std::array<char, ProfileCache::bufferSize> scratch{};
  Profile active;
  ProfileCache first(sd, scratch.data());
  check(!first.load(active) && active.load(json) == ProfileError::none && first.save(active),
        "create a boot layout before shutdown");
  const auto files = sd.files;
  const auto writes = sd.writes;

  sd.activeReadFailure = true;
  ProfileCache reboot(sd, scratch.data());
  check(!reboot.load(active), "cold boot cannot read the existing layout");
  check(active.load(retitle(json, "Bridge after restart")) == ProfileError::none, "prepare a new layout");
  check(!reboot.save(active) && sd.writes == writes && sd.files == files,
        "cold boot does not truncate an existing layout whose contents are unavailable");

  sd.activeReadFailure = false;
  check(reboot.save(active) && sd.files[0] == files[0] && sd.writes == writes + 1,
        "retry discovers the verified layout and writes to its other slot");
  ProfileCache afterRetry(sd, scratch.data());
  check(afterRetry.load(active) && active.title() == "Bridge after restart", "the new layout survives reboot");
}

void retryPublishedCopy(const std::string& json) {
  Slots sd;
  std::array<char, ProfileCache::bufferSize> scratch{};
  Profile active;
  ProfileCache cache(sd, scratch.data());
  check(!cache.load(active) && active.load(json) == ProfileError::none, "start with a new profile");
  OfflineProfiles archive(sd, scratch.data());
  archive.scan();
  PublishedProfileSave published;
  sd.archiveWriteFailure = true;
  constexpr uint32_t initialAttempt = UINT32_MAX - 1000;
  const auto initial = published.poll(active, cache, archive, true, initialAttempt);
  check(!initial.active && initial.archive && sd.writes == 1, "archive failure leaves the active copy saved");
  const auto activeReads = sd.activeReads;
  sd.archiveWriteFailure = false;

  published.poll(active, cache, archive, false, initialAttempt + 9999);
  check(sd.writes == 1 && archive.count() == 0, "avoid retrying before the delay, even after the clock wraps");
  const auto retry = published.poll(active, cache, archive, false, initialAttempt + 10000);
  check(!retry.active && !retry.archive && sd.writes == 2 && archive.contains(active.id()) && sd.activeReads == activeReads,
        "retry the failed archive write without a new snapshot or access to the already saved pair");
  published.poll(active, cache, archive, false, initialAttempt + 20000);
  check(sd.writes == 2 && sd.activeReads == activeReads, "stop retrying after both copies are saved");

  sd.archiveWriteFailure = true;
  check(active.load(retitle(json, "Retry pending")) == ProfileError::none, "prepare a later publication");
  check(published.poll(active, cache, archive, true, 25000).archive, "the newer publication can also require a retry");
  sd.archiveWriteFailure = false;
  check(active.load(retitle(json, "Newest publication")) == ProfileError::none, "prepare a replacement for the pending profile");
  const auto newest = published.poll(active, cache, archive, true, 25001);
  check(!newest.active && !newest.archive && archive.profile(0)->title == "Newest publication",
        "a new snapshot is saved immediately and replaces the pending contents");

  Profile restored;
  ProfileCache afterRestart(sd, scratch.data());
  OfflineProfiles offline(sd, scratch.data());
  check(afterRestart.load(restored) && restored.title() == "Newest publication" &&
        offline.select(restored, active.id(), afterRestart) == OfflineSelection::saved &&
        restored.title() == "Newest publication", "both copies survive restart with the newest publication");
}

}  // namespace

int main(int argc, char** argv) {
  check(argc == 2, "default profile fixture path");
  std::ifstream input(argv[1]);
  const std::string json{std::istreambuf_iterator<char>(input), {}};
  offlineLibrary(json);
  repairDamagedActiveSlot(json);
  preserveUnreadableArchive(json);
  recoverUnindexedArchive(json);
  preserveUnreadableAtBoot(json);
  retryPublishedCopy(json);
  Profile active;
  check(active.load(json) == ProfileError::none, "load built-in profile");
  const std::string builtIn(active.title());
  std::array<char, ProfileCache::bufferSize> bytes{};
  Slots slots;
  ProfileCache cache(slots, bytes.data());
  check(!cache.load(active) && active.title() == builtIn, "empty storage keeps the built-in profile");
  check(cache.save(active) && slots.writes == 1, "save the first valid profile");
  check(cache.save(active) && slots.writes == 1, "skip identical snapshots after reconnect");

  check(active.load(retitle(json, "Second")) == ProfileError::none && cache.save(active) && slots.writes == 2,
        "publish a second profile to the alternate slot");
  {
    ProfileCache reboot(slots, bytes.data());
    check(reboot.load(active) && active.title() == "Second", "boot selects the newest complete generation");
    check(reboot.save(active) && slots.writes == 2, "reboot also avoids duplicate writes");
  }

  const auto intact = slots.files;
  check(active.load(retitle(json, "Third")) == ProfileError::none, "prepare a third profile");
  slots.interrupt = true;
  check(!cache.save(active), "interrupted write fails");
  slots.interrupt = false;
  {
    ProfileCache reboot(slots, bytes.data());
    check(reboot.load(active) && active.title() == "Second", "interrupted write leaves the previous generation readable");
    check(active.load(retitle(json, "Third")) == ProfileError::none, "restore attempted update");
    slots.damageWrite = true;
    check(!reboot.save(active), "a successful write still needs a valid read-back");
    slots.damageWrite = false;
    check(reboot.save(active), "retry a failed save in the same inactive slot");
  }
  {
    ProfileCache reboot(slots, bytes.data());
    check(reboot.load(active) && active.title() == "Third", "reopen after a verified retry");
  }

  slots.files = intact;
  slots.files[1].back() ^= 1;
  {
    ProfileCache reboot(slots, bytes.data());
    check(reboot.load(active) && active.title() == builtIn, "CRC failure falls back to the older profile");
  }
  constexpr char wrongSchema[] =
      "\x50\x33\x32\x43\x01\x00\x00\x00\x63\x00\x00\x00\x00\x00\x00\x00"
      "\x02\x00\x00\x00\x36\x9a\x51\x02\x7b\x7d";
  slots.files[1].assign(wrongSchema, sizeof(wrongSchema) - 1);
  {
    ProfileCache reboot(slots, bytes.data());
    check(reboot.load(active) && active.title() == builtIn, "valid CRC cannot bypass validation of profile schema");
  }
  slots.files[0] = slots.files[1];
  {
    ProfileCache reboot(slots, bytes.data());
    check(!reboot.load(active), "both records have an invalid profile schema");
    check(reboot.save(active), "inspected invalid records allow a replacement");
    check(reboot.load(active) && active.title() == builtIn, "replacement of an invalid record survives reboot");
  }
  slots.files = intact;
  slots.files[1].resize(ProfileCache::bufferSize + 1);
  slots.files[0].resize(8);
  {
    ProfileCache reboot(slots, bytes.data());
    check(active.load(json) == ProfileError::none && !reboot.load(active) && active.title() == builtIn,
          "oversized and truncated files leave the built-in profile in place");
  }
  std::cout << "Profile cache and offline library durability scenarios passed\n";
}
