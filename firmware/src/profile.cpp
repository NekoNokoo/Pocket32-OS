#include <pocket32/language.hpp>
#include <pocket32/base64.hpp>
#include <pocket32/profile.hpp>
#include <pocket32/utf8.hpp>

#include <initializer_list>
#include <memory>

#include <yyjson.h>

namespace pocket {
namespace {
using Text = std::string_view;
using Value = yyjson_val*;

constexpr size_t maxPages = 12;
constexpr size_t maxWidgets = 32;
constexpr size_t maxAssets = 8;

Value get(Value object, Text key) {
  return key.empty() ? nullptr : yyjson_obj_getn(object, key.data(), key.size());
}

Text text(Value value) {
  const auto* data = yyjson_get_str(value);
  return data ? Text(data, yyjson_get_len(value)) : Text{};
}

Text field(Value object, Text key) { return text(get(object, key)); }

bool shape(Value object, std::initializer_list<Text> required, std::initializer_list<Text> optional = {}) {
  if (!yyjson_is_obj(object) || yyjson_obj_size(object) > required.size() + optional.size()) return false;
  for (const auto name : required) {
    if (!get(object, name)) return false;
  }
  size_t index, count;
  Value key, value;
  yyjson_obj_foreach(object, index, count, key, value) {
    const auto name = text(key);
    const bool known = std::find(required.begin(), required.end(), name) != required.end() ||
                       std::find(optional.begin(), optional.end(), name) != optional.end();
    if (!known || get(object, name) != value || yyjson_is_null(value)) return false;
  }
  return true;
}

bool idValid(Text id) {
  const auto alphanumeric = [](unsigned char c) {
    return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9');
  };
  if (id.empty() || id.size() > 64 || !alphanumeric(id.front())) return false;
  return std::all_of(id.begin() + 1, id.end(), [&](unsigned char c) {
    return alphanumeric(c) || c == '_' || c == '.' || c == '-';
  });
}

bool isSpace(uint32_t rune) {
  return rune == 0x20 || rune == 0xa0 || rune == 0x1680 ||
         (rune >= 0x2000 && rune <= 0x200a) || rune == 0x2028 || rune == 0x2029 ||
         rune == 0x202f || rune == 0x205f || rune == 0x3000;
}

// yyjson validates the UTF-8 before fields reach this code.
bool labelValid(Text label, size_t limit) {
  bool visible = false;
  size_t count = 0;
  while (!label.empty()) {
    const auto rune = nextRune(label);
    if (rune < 0x20 || (rune >= 0x7f && rune <= 0x9f) || ++count > limit) return false;
    visible |= !isSpace(rune);
  }
  return visible;
}

bool integer(Value object, Text key, int low, int high) {
  const auto value = get(object, key);
  return yyjson_is_int(value) && yyjson_get_uint(value) >= unsigned(low) && yyjson_get_uint(value) <= unsigned(high);
}

bool optionalString(Value object, Text key) {
  const auto value = get(object, key);
  return !value || yyjson_is_str(value);
}

int number(Value value, Text fieldName) { return yyjson_get_int(get(value, fieldName)); }

constexpr std::array<Text, 12> kinds{
    "text", "metric", "progress", "action", "page", "image", "clock", "gauge", "separator", "status", "media", "history"};

MetricKey metric(Text source) {
  for (size_t i = 0; i < metricSources.size(); ++i) {
    if (source == metricSources[i]) return static_cast<MetricKey>(i + 1);
  }
  return parseLogicalCPUSource(source) ? MetricKey::logicalCPU : MetricKey::none;
}

Rect rect(Value widget) {
  return {number(widget, "x"), number(widget, "y"), number(widget, "w"), number(widget, "h")};
}

Value pages(Value root) { return get(root, "pages"); }
Value widgets(Value page) { return get(page, "widgets"); }
Value rootOf(const yyjson_doc* doc) { return yyjson_doc_get_root(doc); }

std::optional<size_t> findPage(Value catalog, Text id) {
  size_t index, count;
  Value page;
  yyjson_arr_foreach(catalog, index, count, page) {
    if (field(page, "id") == id) return index;
  }
  return std::nullopt;
}

bool raster(Text bits, int width, int height, uint8_t* out = nullptr) {
  const auto stride = size_t((width + 7) / 8);
  const auto rowMask = width % 8 == 0 ? 0 : 0xffu >> (width % 8);
  return readBase64(bits, stride * height, [&](size_t offset, uint8_t value) {
    if ((offset + 1) % stride == 0 && (value & rowMask)) return false;
    if (out) out[offset] = value;
    return true;
  });
}

bool validAssets(Value assets) {
  if (!assets) return true;
  if (!yyjson_is_obj(assets) || yyjson_obj_size(assets) > maxAssets) return false;
  size_t total = 0, index, count;
  Value key, asset;
  yyjson_obj_foreach(assets, index, count, key, asset) {
    const auto id = text(key);
    if (!idValid(id) || get(assets, id) != asset || !shape(asset, {"name", "width", "height", "bits"}) ||
        !labelValid(field(asset, "name"), 80) || !integer(asset, "width", 1, 800) ||
        !integer(asset, "height", 1, 800)) return false;
    const int w = number(asset, "width"), h = number(asset, "height");
    if (w * h > panelWidth * panelHeight) return false;
    total += size_t((w + 7) / 8) * h;
    if (total > maxImageBytes || !raster(field(asset, "bits"), w, h)) return false;
  }
  return true;
}

constexpr Text buttons[3][3]{
    {"left.short", "left.long", "left.double"},
    {"right.short", "right.long", "right.double"},
    {"home.short", "home.long", "home.double"},
};

bool buttonKey(Text candidate) {
  for (const auto& key : buttons) {
    for (const auto gesture : key) {
      if (gesture == candidate) return true;
    }
  }
  return false;
}

bool validButtons(Value bindings, Value catalog) {
  if (!bindings) return true;
  if (!yyjson_is_obj(bindings) || yyjson_obj_size(bindings) > 9) return false;
  size_t index, count;
  Value key, binding;
  yyjson_obj_foreach(bindings, index, count, key, binding) {
    const auto name = text(key);
    if (!buttonKey(name) || get(bindings, name) != binding || !shape(binding, {"kind"}, {"target"}) ||
        !optionalString(binding, "target")) return false;
    const auto kind = field(binding, "kind");
    const auto target = field(binding, "target");
    if (kind == "page") {
      if (!findPage(catalog, target)) return false;
    } else if (kind == "action") {
      if (!idValid(target)) return false;
    } else if ((kind != "home" && kind != "next" && kind != "previous") || !target.empty()) {
      return false;
    }
  }
  return true;
}

int option(Value obj, Text key, int fallback) { return get(obj, key) ? number(obj, key) : fallback; }
bool flag(Value obj, Text key, bool fallback) { return get(obj, key) ? yyjson_get_bool(get(obj, key)) : fallback; }
Style styleOf(Value s) {
  return {field(s, "card"),      field(s, "align"),       field(s, "symbol"),     field(s, "density"),
          field(s, "layout"),    option(s, "radius", 17), option(s, "stroke", 2), number(s, "min"),
          option(s, "max", 100), number(s, "interval"),   flag(s, "title", true), flag(s, "units", true)};
}
bool validStyle(Value s) {
  return shape(s, {},
               {"card", "radius", "stroke", "align", "symbol", "title", "units", "density", "layout", "min", "max",
                "interval"}) &&
         (!get(s, "card") || (text(get(s, "card")) == "outline" || text(get(s, "card")) == "plain" ||
                              text(get(s, "card")) == "black" || text(get(s, "card")) == "pill")) &&
         (!get(s, "radius") || integer(s, "radius", 0, 100)) && (!get(s, "stroke") || integer(s, "stroke", 0, 6)) &&
         (!get(s, "align") ||
          (text(get(s, "align")) == "left" || text(get(s, "align")) == "center" || text(get(s, "align")) == "right")) &&
         (!get(s, "symbol") || idValid(text(get(s, "symbol")))) &&
         (!get(s, "title") || yyjson_is_bool(get(s, "title"))) &&
         (!get(s, "units") || yyjson_is_bool(get(s, "units"))) &&
         (!get(s, "density") || (text(get(s, "density")) == "compact" || text(get(s, "density")) == "normal" ||
                                 text(get(s, "density")) == "airy")) &&
         (!get(s, "layout") ||
          (text(get(s, "layout")) == "auto" || text(get(s, "layout")) == "dots" || text(get(s, "layout")) == "solid" ||
           text(get(s, "layout")) == "segments" || text(get(s, "layout")) == "absolute" ||
           text(get(s, "layout")) == "both" || text(get(s, "layout")) == "right" || text(get(s, "layout")) == "below" ||
           text(get(s, "layout")) == "time" || text(get(s, "layout")) == "date" || text(get(s, "layout")) == "icon" ||
           text(get(s, "layout")) == "text" || text(get(s, "layout")) == "horizontal" ||
           text(get(s, "layout")) == "tile")) &&
         (!get(s, "min") || integer(s, "min", 0, 1000000)) && (!get(s, "max") || integer(s, "max", 1, 1000000)) &&
         (!get(s, "interval") || integer(s, "interval", 250, 60000)) && number(s, "min") < option(s, "max", 100);
}
ProfileError validateWidgets(Value catalog, Value assets, int width, int height, int version) {
  size_t pageIndex, pageCount;
  Value page;
  yyjson_arr_foreach(catalog, pageIndex, pageCount, page) {
    std::array<Text, maxWidgets> groups{};
    size_t index, count;
    Value widget;
    yyjson_arr_foreach(widgets(page), index, count, widget) {
      if (!shape(widget, {"id", "kind", "label", "x", "y", "w", "h"}, {"source", "target", "group", "icon", "fontSize", "style"}) ||
          !optionalString(widget, "source") || !optionalString(widget, "target") || !optionalString(widget, "icon") ||
          !idValid(field(widget, "id")) || !yyjson_is_str(get(widget, "label"))) return ProfileError::structure;
      const auto label = field(widget, "label");
      const auto icon = get(widget, "icon");
      if (!labelValid(label, 80) && !(label.empty() && icon)) return ProfileError::structure;
      for (size_t i = 0; i < index; ++i) {
        if (field(yyjson_arr_get(widgets(page), i), "id") == field(widget, "id")) return ProfileError::structure;
      }
      if (!integer(widget, "x", 0, width) || !integer(widget, "y", 0, height) ||
          !integer(widget, "w", 48, width) || !integer(widget, "h", 40, height)) return ProfileError::geometry;
      const auto box = rect(widget);
      if (box.x > width - box.width || box.y > height - box.height) return ProfileError::geometry;
      const auto kind = field(widget, "kind");
      if (get(widget, "fontSize") && (version < 2 || kind == "image" || kind == "separator" ||
          !integer(widget, "fontSize", minWidgetFontSize, maxWidgetFontSize))) return ProfileError::structure;
      if (icon && (kind != "action" || !idValid(text(icon)) || !get(assets, text(icon)))) return ProfileError::reference;
      const auto source = field(widget, "source");
      const auto target = field(widget, "target");
      if (std::find(kinds.begin(), kinds.end(), kind) == kinds.end()) return ProfileError::structure;
      const auto style = get(widget, "style");
      if ((style && !validStyle(style)) ||
          (version < 3 && (style || kind == "history" || kind == "media" ||
                           (metric(source) >= MetricKey::readerBattery && metric(source) < MetricKey::logicalCPU))))
        return ProfileError::structure;
      const bool reading = kind == "history" || kind == "metric" || kind == "progress" || kind == "gauge";
      const auto metricKey = metric(source);
      if (reading ? metricKey == MetricKey::none : !source.empty()) return ProfileError::reference;
      if (reading && kind != "metric" &&
          ((version < 3 && metricUnit(metricKey) != MetricUnit::percent) || metricKey == MetricKey::networkLink ||
           metricKey == MetricKey::systemPower))
        return ProfileError::reference;
      if (kind == "page") {
        if (!findPage(catalog, target)) return ProfileError::reference;
      } else if (kind == "image") {
        if (!get(assets, target)) return ProfileError::reference;
      } else if (kind == "action" ? !idValid(target) : !target.empty()) {
        return ProfileError::reference;
      }
      const auto group = get(widget, "group");
      if (group) {
        groups[index] = text(group);
        if (!idValid(groups[index])) return ProfileError::reference;
      }
    }
    for (const auto group : groups) {
      if (!group.empty() && std::count(groups.begin(), groups.end(), group) < 2) return ProfileError::reference;
    }
  }
  return ProfileError::none;
}

ProfileError validate(Value root) {
  if (!shape(root, {"version", "id", "title", "orientation", "refreshMs", "pages"}, {"buttons", "assets"}) ||
      !idValid(field(root, "id")) || !labelValid(field(root, "title"), 60) ||
      !integer(root, "refreshMs", 250, 10000)) return ProfileError::structure;
  if (!integer(root, "version", 1, 3)) return ProfileError::version;
  const auto orientation = field(root, "orientation");
  if (orientation != "portrait" && orientation != "landscape") return ProfileError::structure;
  const auto catalog = pages(root);
  if (!yyjson_is_arr(catalog) || yyjson_arr_size(catalog) < 1 || yyjson_arr_size(catalog) > maxPages)
    return ProfileError::structure;
  size_t index, count;
  Value page;
  yyjson_arr_foreach(catalog, index, count, page) {
    if ((number(root, "version") < 3 && yyjson_obj_size(page) > 3) ||
        !((!get(page, "island") || (text(get(page, "island")) == "full" || text(get(page, "island")) == "compact" ||
                                    text(get(page, "island")) == "hidden")) &&
          (!get(page, "theme") || (text(get(page, "theme")) == "outline" || text(get(page, "theme")) == "plain" ||
                                   text(get(page, "theme")) == "black")) &&
          (!get(page, "indicators") || integer(page, "indicators", 0, 31)) &&
          (!get(page, "dots") || yyjson_is_bool(get(page, "dots"))) &&
          (!get(page, "preferredSource") || labelValid(text(get(page, "preferredSource")), 128))) ||
        !shape(page, {"id", "title", "widgets"}, {"island", "theme", "indicators", "dots", "preferredSource"}) ||
        !idValid(field(page, "id")) || !labelValid(field(page, "title"), 60) || !yyjson_is_arr(widgets(page)) ||
        yyjson_arr_size(widgets(page)) > maxWidgets || findPage(catalog, field(page, "id")) != index)
      return ProfileError::structure;
  }
  const auto assets = get(root, "assets");
  if (!validAssets(assets)) return ProfileError::asset;
  if (!validButtons(get(root, "buttons"), catalog)) return ProfileError::reference;
  const auto mode = orientation == "portrait" ? Orientation::portrait : Orientation::landscape;
  return validateWidgets(catalog, assets, logicalWidth(mode), logicalHeight(mode), number(root, "version"));
}

PageInput invoke(Value catalog, size_t pageIndex, Text kind, Text target) {
  const auto count = yyjson_arr_size(catalog);
  if (pageIndex >= count) return {};
  if (kind == "action") return {std::nullopt, target};
  if (kind == "page") return {findPage(catalog, target), {}};
  if (kind == "home") return {0, {}};
  if (kind == "next") return {(pageIndex + 1) % count, {}};
  if (kind == "previous") return {(pageIndex + count - 1) % count, {}};
  return {};
}
}  // namespace

Profile::~Profile() { clear(); }

void Profile::clear() {
  yyjson_doc_free(document_);
  document_ = nullptr;
  profile_ = nullptr;
}

ProfileError Profile::load(Text json, bool builtIn) {
  if (json.empty() || json.size() > maxProfileBytes) return ProfileError::size;
  yyjson_read_err error{};
  // With no in-situ flag the reader copies its input and never modifies it.
  std::unique_ptr<yyjson_doc, decltype(&yyjson_doc_free)> parsed(
      yyjson_read_opts(const_cast<char*>(json.data()), json.size(), 0, allocator_, &error), &yyjson_doc_free);
  if (!parsed) return error.code == YYJSON_READ_ERROR_MEMORY_ALLOCATION ? ProfileError::memory : ProfileError::json;
  const auto result = adopt(parsed.get(), rootOf(parsed.get()));
  if (result == ProfileError::none) { parsed.release(); builtIn_ = builtIn; }
  return result;
}

ProfileError Profile::adopt(yyjson_doc* document, Value candidate) {
  if (const auto result = validate(candidate); result != ProfileError::none) return result;
  yyjson_doc_free(document_);
  document_ = document;
  profile_ = candidate; builtIn_ = false;
  return ProfileError::none;
}

Text Profile::id() const { return field(profile_, "id"); }
Text Profile::title() const { return builtIn_ ? Text(tr(field(profile_, "title").data())) : field(profile_, "title"); }
int Profile::refreshMs() const { return number(profile_, "refreshMs"); }
size_t Profile::pageCount() const { return yyjson_arr_size(pages(profile_)); }
std::optional<size_t> Profile::pageIndex(Text id) const { return findPage(pages(profile_), id); }

Orientation Profile::orientation() const {
  return field(profile_, "orientation") == "landscape" ? Orientation::landscape : Orientation::portrait;
}

std::optional<PageView> Profile::page(size_t index) const {
  const auto page = yyjson_arr_get(pages(profile_), index);
  if (!page) return std::nullopt;
  return PageView{
      field(page, "id"), builtIn_ ? Text(tr(field(page, "title").data())) : field(page, "title"), yyjson_arr_size(widgets(page)), number(profile_, "version") == 3,
      field(page, "island"), field(page, "theme"), option(page, "indicators", 30), flag(page, "dots", false)};
}

std::optional<WidgetView> Profile::widget(size_t pageIndex, size_t widgetIndex) const {
  const auto widget = yyjson_arr_get(widgets(yyjson_arr_get(pages(profile_), pageIndex)), widgetIndex);
  if (!widget) return std::nullopt;
  const auto it = std::find(kinds.begin(), kinds.end(), field(widget, "kind"));
  const auto source = field(widget, "source");
  return WidgetView{field(widget, "id"),
                    builtIn_ ? Text(tr(field(widget, "label").data())) : field(widget, "label"),
                    field(widget, "target"),
                    field(widget, "group"),
                    field(widget, "icon"),
                    static_cast<WidgetKind>(it - kinds.begin()),
                    metric(source),
                    rect(widget),
                    parseLogicalCPUSource(source).value_or(LogicalCPU{}),
                    number(widget, "fontSize"),
                    styleOf(get(widget, "style"))};
}

std::optional<LogicalCPU> parseLogicalCPUSource(std::string_view source) {
  constexpr std::string_view prefix = "cpu.logical.";
  constexpr std::string_view suffix = ".percent";
  if (source.size() < prefix.size() + suffix.size() + 3 || source.substr(0, prefix.size()) != prefix ||
      source.substr(source.size() - suffix.size()) != suffix) {
    return std::nullopt;
  }
  source.remove_prefix(prefix.size());
  source.remove_suffix(suffix.size());
  const auto dot = source.find('.');
  if (dot == source.npos) return std::nullopt;
  const auto parse = [](std::string_view digits) -> std::optional<uint16_t> {
    if (digits.empty() || digits.size() > 4 || (digits.size() > 1 && digits.front() == '0')) return std::nullopt;
    uint16_t number = 0;
    for (const char digit : digits) {
      if (digit < '0' || digit > '9') return std::nullopt;
      number = uint16_t(number * 10 + digit - '0');
    }
    return number;
  };
  const auto first = parse(source.substr(0, dot));
  const auto second = parse(source.substr(dot + 1));
  if (!first || !second) return std::nullopt;
  return LogicalCPU{*first, *second};
}

std::optional<ImageView> Profile::image(Text id) const {
  const auto asset = get(get(profile_, "assets"), id);
  if (!asset) return std::nullopt;
  const int w = number(asset, "width"), h = number(asset, "height");
  return ImageView{w, h, size_t((w + 7) / 8) * h};
}

bool Profile::decodeImage(Text id, uint8_t* buffer, size_t size) const {
  const auto info = image(id);
  if (!info || !buffer || size < info->bytes) return false;
  const auto asset = get(get(profile_, "assets"), id);
  return raster(field(asset, "bits"), info->width, info->height, buffer);
}

bool Profile::overridesHomePress() const {
  const auto binding = get(get(profile_, "buttons"), "home.short");
  const auto kind = field(binding, "kind");
  return !kind.empty() && kind != "home";
}

PageInput Profile::button(size_t pageIndex, Button key, Gesture gesture) const {
  const auto index = static_cast<unsigned>(key);
  const auto press = static_cast<unsigned>(gesture);
  if (index >= 3 || press < 1 || press > 3) return {};
  const auto root = profile_;
  const auto binding = get(get(root, "buttons"), buttons[index][press - 1]);
  return invoke(pages(root), pageIndex, field(binding, "kind"), field(binding, "target"));
}

PageInput Profile::tap(size_t pageIndex, Point point) const {
  const auto catalog = pages(profile_);
  const auto items = widgets(yyjson_arr_get(catalog, pageIndex));
  for (auto pos = yyjson_arr_size(items); pos > 0; --pos) {
    const auto widget = yyjson_arr_get(items, pos - 1);
    const auto kind = field(widget, "kind");
    if (kind == "media") {
      const auto b = rect(widget);
      if (point.x >= b.x && point.x < b.x + b.width && point.y >= b.y + b.height - controlHeight(b) &&
          point.y < b.y + b.height)
        return {std::nullopt, mediaControl(b, (point.x - b.x) * controlCount(b) / b.width)};
      continue;
    }
    if (kind != "page" && kind != "action") continue;
    const auto box = rect(widget);
    if (point.x >= box.x && point.x < box.x + box.width && point.y >= box.y && point.y < box.y + box.height)
      return invoke(catalog, pageIndex, kind, field(widget, "target"));
  }
  return {};
}

PageInput Profile::swipe(size_t pageIndex, Point first, Point last) const {
  const int64_t dx = int64_t(last.x) - first.x, dy = int64_t(last.y) - first.y;
  const auto abs = [](int64_t value) { return value < 0 ? -value : value; };
  if (abs(dx) <= 38 || abs(dx) <= abs(dy)) return {};
  return invoke(pages(profile_), pageIndex, dx > 0 ? "previous" : "next", {});
}

}  // namespace pocket
