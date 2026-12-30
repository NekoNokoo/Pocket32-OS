#pragma once

#include <array>
#include <cstdint>
#include <optional>
#include <string_view>

namespace pocket {

using RtcRegisters = std::array<uint8_t, 7>;
inline constexpr int64_t firstRtcEpoch = 1577836800;  // 2020-01-01
inline constexpr int64_t endRtcEpoch = 4102444800;    // 2100-01-01
inline constexpr uint8_t rtcStop = 0x20;
inline constexpr uint8_t rtcTestModes = 0x88;

constexpr bool validRtcEpoch(int64_t epoch) {
  return epoch >= firstRtcEpoch && epoch < endRtcEpoch;
}

struct RtcInputTime {
  int64_t epoch;
  uint32_t acceptedAt;

  constexpr std::optional<int64_t> at(uint32_t now) const {
    if (!validRtcEpoch(epoch)) return std::nullopt;
    const auto current = epoch + uint32_t(now - acceptedAt) / 1000;
    return validRtcEpoch(current) ? std::optional<int64_t>(current) : std::nullopt;
  }
};

constexpr int clockMinute(int64_t epoch) {
  return validRtcEpoch(epoch) ? int(epoch / 60 % 1440) : -1;
}

constexpr int rtcMonthDays(int year, int month) {
  constexpr int days[]{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31};
  return days[month - 1] + (month == 2 && year % 4 == 0);
}

constexpr int fromBcd(uint8_t byte) {
  const int low = byte & 15;
  const int high = byte >> 4;
  return low < 10 && high < 10 ? 10 * high + low : -1;
}

constexpr uint8_t toBcd(int number) {
  return uint8_t((number / 10 << 4) | (number % 10));
}

constexpr std::optional<int64_t> decodeBm8563(uint8_t control, const RtcRegisters& fields) {
  if ((control & (rtcStop | rtcTestModes)) || (fields[0] & 0x80) || (fields[5] & 0x80)) return std::nullopt;
  const int second = fromBcd(fields[0] & 0x7f);
  const int minute = fromBcd(fields[1] & 0x7f);
  const int hour = fromBcd(fields[2] & 0x3f);
  const int day = fromBcd(fields[3] & 0x3f);
  const int month = fromBcd(fields[5] & 0x1f);
  const int year = 2000 + fromBcd(fields[6]);
  if (second < 0 || second > 59 || minute < 0 || minute > 59 || hour < 0 || hour > 23 ||
      year < 2020 || month < 1 || month > 12 || day < 1 || day > rtcMonthDays(year, month)) return std::nullopt;

  int64_t days = day - 1;
  for (int priorYear = 2020; priorYear < year; ++priorYear) days += 365 + (priorYear % 4 == 0);
  for (int priorMonth = 1; priorMonth < month; ++priorMonth) days += rtcMonthDays(year, priorMonth);
  return firstRtcEpoch + days * 86400 + hour * 3600 + minute * 60 + second;
}

constexpr std::optional<RtcRegisters> encodeBm8563(int64_t epoch) {
  if (!validRtcEpoch(epoch)) return std::nullopt;
  const int64_t elapsed = epoch - firstRtcEpoch;
  const int second = int(elapsed % 60);
  const int minute = int(elapsed / 60 % 60);
  const int hour = int(elapsed / 3600 % 24);
  int days = int(elapsed / 86400);
  const auto weekday = uint8_t((days + 3) % 7);  // 2020-01-01 was Wednesday.
  int year = 2020;
  for (int length = 366; days >= length; length = 365 + (year % 4 == 0)) {
    days -= length;
    ++year;
  }
  int month = 1;
  while (days >= rtcMonthDays(year, month)) days -= rtcMonthDays(year, month++);
  return RtcRegisters{toBcd(second), toBcd(minute), toBcd(hour), toBcd(days + 1),
                      weekday, toBcd(month), toBcd(year - 2000)};
}

constexpr std::array<char, 13> formatRtcUtcInput(int64_t epoch) {
  std::array<char, 13> text{};
  const auto fields = encodeBm8563(epoch);
  if (!fields) return text;
  const auto putPair = [&text](size_t offset, int number) {
    text[offset] = char('0' + number / 10);
    text[offset + 1] = char('0' + number % 10);
  };
  putPair(0, 20);
  putPair(2, fromBcd((*fields)[6]));
  putPair(4, fromBcd((*fields)[5]));
  putPair(6, fromBcd((*fields)[3]));
  putPair(8, fromBcd((*fields)[2]));
  putPair(10, fromBcd((*fields)[1]));
  return text;
}

constexpr std::optional<int64_t> parseRtcUtcInput(std::string_view digits) {
  if (digits.size() != 12) return std::nullopt;
  for (const char digit : digits) if (digit < '0' || digit > '9') return std::nullopt;
  const auto part = [digits](size_t i) { return (digits[i] - '0') * 10 + (digits[i + 1] - '0'); };
  const auto year = part(0) * 100 + part(2);
  const auto month = part(4);
  const auto day = part(6);
  const auto hour = part(8);
  const auto minute = part(10);
  if (year < 2020 || year >= 2100 || month < 1 || month > 12 || day < 1 || day > rtcMonthDays(year, month) ||
      hour > 23 || minute > 59) return std::nullopt;
  return decodeBm8563(0, {0, toBcd(minute), toBcd(hour), toBcd(day), 0, toBcd(month), toBcd(year - 2000)});
}

}  // namespace pocket
