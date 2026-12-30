#pragma once

#include <cstddef>
#include <cstdio>

namespace pocket {

inline constexpr size_t networkHostCount = 4;
inline constexpr size_t hostPathCapacity = 64;

inline bool connectionSlotDirectory(size_t host, char (&path)[hostPathCapacity]) {
  if (host >= networkHostCount) return false;
  if (host == 0) std::snprintf(path, sizeof(path), "/.pocket32");
  else std::snprintf(path, sizeof(path), "/.pocket32/host-%u", unsigned(host + 1));
  return true;
}

inline bool connectionSlotPath(size_t host, const char* file, char (&path)[hostPathCapacity]) {
  char directory[hostPathCapacity]{};
  if (!connectionSlotDirectory(host, directory)) return false;
  const int length = std::snprintf(path, sizeof(path), "%s/%s", directory, file);
  return length >= 0 && size_t(length) < sizeof(path);
}

}  // namespace pocket
