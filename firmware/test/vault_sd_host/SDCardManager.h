#pragma once

#include <FsLib/FsLib.h>

class HostSDCardManager {
 public:
  FsVolume volume;
  bool hideEntries = false;

  bool exists(const char* path) { return !hideEntries && volume.exists(path); }
  bool ensureDirectoryExists(const char* path) {
    auto file = volume.open(path);
    if (!file) return volume.mkdir(path);
    const bool directory = file.isDirectory();
    return file.close() && directory;
  }
  FsFile open(const char* path, oflag_t flags) { return volume.open(path, flags); }
  bool remove(const char* path) { return volume.remove(path); }
  bool syncFilesystem() {
    FsFile root;
    if (!root.openRoot(&volume)) return false;
    const bool synced = root.sync();
    return root.close() && synced;
  }
};

inline HostSDCardManager SdMan;
