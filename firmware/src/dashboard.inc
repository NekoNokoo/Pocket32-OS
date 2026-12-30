// Included after Screen and reading(), within the renderer's private namespace.
class Dashboard {
  Screen& s;
  const ScreenReadings& data;
  bool ink = true;
  static Rect inset(Rect b, int p) { return {b.x + p, b.y + p, b.width - 2 * p, b.height - 2 * p}; }
  void rounded(Rect b, int r, bool color) {
    if (b.empty()) return;
    r = std::min({r, b.width / 2, b.height / 2});
    for (int j = 0; j < b.height; ++j) {
      const float dy = std::max(0.f, r - 0.5f - std::min(j, b.height - 1 - j));
      int dx = int(r - std::sqrt(r * r - dy * dy) + .5f);
      s.fill({b.x + dx, b.y + j, b.width - 2 * dx, 1}, color);
    }
  }
  static const dashboardFont::Glyph& glyph(uint32_t c) {
    const auto a = std::begin(dashboardFont::glyphs), b = std::end(dashboardFont::glyphs);
    const auto it = std::lower_bound(a, b, c, [](const auto& g, uint32_t v) { return g.rune < v; });
    return it != b && it->rune == c ? *it : a['?' - ' '];
  }
  void text(Text t, Rect b, int size, Text align = {}, bool numeric = false, int minSize = 13) {
    if (t.empty() || b.width < 4 || b.height < 5) return;
    int width = 0, top = 0, bottom = 0;
    Text rest = t;
    while (!rest.empty()) {
      auto& g = glyph(nextRune(rest));
      width += g.advance - (size >= 80 ? 2 : 0);
      top = std::min(top, int(g.top));
      bottom = std::max(bottom, g.top + g.height);
    }
    if (!width || top == bottom) return;
    int px = std::min(size, b.height * 80 / (bottom - top));
    bool ellipsis = false;
    if (width * px > b.width * 80) {
      int fit = b.width * 80 / width;
      if (numeric || fit >= minSize)
        px = fit;
      else {
        px = std::min(px, minSize);
        width = glyph(0x2026).advance;
        rest = t;
        while (!rest.empty()) {
          auto prev = rest;
          int n = glyph(nextRune(rest)).advance;
          if ((width + n) * px > b.width * 80) {
            t.remove_suffix(prev.size());
            ellipsis = true;
            break;
          }
          width += n;
        }
      }
    }
    if (px < 4) return;
    int x = b.x + (align == "left"    ? 0
                   : align == "right" ? b.width - width * px / 80
                                      : (b.width - width * px / 80) / 2);
    int base = b.y + (b.height - (bottom - top) * px / 80) / 2 - top * px / 80, pen = 0;
    while (!t.empty() || ellipsis) {
      uint32_t c;
      if (t.empty()) {
        c = 0x2026;
        ellipsis = false;
      } else
        c = nextRune(t);
      const auto& g = glyph(c);
      int left = x + (pen + g.left) * px / 80, y = base + g.top * px / 80;
      int w = (g.width * px + 40) / 80, h = (g.height * px + 40) / 80;
      for (int j = 0; j < h; ++j) {
        if (y + j < b.y || y + j >= b.y + b.height) continue;
        int off = g.offset + ((2 * j + 1) * g.height / (2 * h)) * ((g.width + 7) / 8), run = -1;
        for (int i = 0; i <= w; ++i) {
          int k = (2 * i + 1) * g.width / (2 * w);
          bool on = i < w && left + i >= b.x && left + i < b.x + b.width &&
                    (dashboardFont::pixels[off + k / 8] & (128 >> (k % 8)));
          if (on && run < 0) run = i;
          if (!on && run >= 0) {
            s.fill({left + run, y + j, i - run, 1}, ink);
            run = -1;
          }
        }
      }
      pen += g.advance - (size >= 80 ? 2 : 0);
    }
  }
  void icon(Text id, Rect b) {
    if (!b.empty()) s.image(b, {80, 80, 800}, symbolBits(id), !ink);
  }
  void caption(Text label, Text id, Rect r, int px, Text align) {
    if (!id.empty() && r.width > 2 * r.height) {
      int d = std::min(40, r.height);
      icon(id, {r.x, r.y + (r.height - d) / 2, d, d});
      r.x += d + 6;
      r.width -= d + 6;
    }
    text(label, r, px, align);
  }
  void meter(Rect r, float fraction, Text mode) {
    const int h = r.height, w = r.width;
    if (r.empty()) return;
    if (mode == "segments") {
      int n = std::max(1, w / 18);
      for (int i = 0; i < n; ++i) {
        Rect seg{r.x + i * w / n, r.y, w / n - 3, h};
        rounded(seg, h / 2, ink);
        if (i >= int(n * fraction + .5f)) rounded(inset(seg, 1), h / 2, !ink);
      }
      return;
    }
    if (mode == "solid") {
      rounded(r, h / 2, ink);
      rounded(inset(r, 2), h / 2, !ink);
    }
    int length = int(w * fraction + .5f);
    rounded({r.x, r.y, length, h}, h / 2, ink);
    if (mode != "solid") {
      int d = std::clamp(h / 3, 2, 7);
      for (int i = w - d; i >= length + (length ? d : 0); i -= std::max(8, h - 3))
        rounded({r.x + i, r.y + (h - d) / 2, d, d}, d / 2, ink);
    }
  }
  void gauge(int cx, int cy, int d, float fraction) {
    if (d <= 12) return;
    const int thick = std::max(3, d / 11), radius = (d - thick) / 2;
    const float theta = fraction * 6.283185307f, ex = std::sin(theta) * radius, ey = -std::cos(theta) * radius;
    const auto sq = [](int n) { return n * n; };
    const int cap = thick / 2, dx = int(std::round(ex)), dy = int(std::round(ey));
    for (int y = -d / 2; y <= d / 2; ++y) {
      for (int x = -d / 2; x <= d / 2; ++x) {
        int q = x * x + y * y;
        if (q > sq(radius + cap) || q < sq(radius - cap)) continue;
        const bool sector = fraction <= .5f ? (x >= 0 && x * ey >= y * ex) : (x >= 0 || x * ey >= y * ex);
        if ((q >= sq(radius - 1) && q < sq(radius + 1)) ||
            (fraction > 0 && (sector || sq(x) + sq(y + radius) <= sq(cap) || sq(x - dx) + sq(y - dy) <= sq(cap))))
          s.fill({cx + x, cy + y, 1, 1}, ink);
      }
    }
  }
  void clock(const WidgetView& v, Rect b) {
    const Text days[]{pocket::tr("Воскресенье"), pocket::tr("Понедельник"), pocket::tr("Вторник"), pocket::tr("Среда"), pocket::tr("Четверг"), pocket::tr("Пятница"), pocket::tr("Суббота")};
    const char* months[]{"",     pocket::tr("января"),  pocket::tr("февраля"),  pocket::tr("марта"),   pocket::tr("апреля"), pocket::tr("мая"),    pocket::tr("июня"),
                                   pocket::tr("июля"), pocket::tr("августа"), pocket::tr("сентября"), pocket::tr("октября"), pocket::tr("ноября"), pocket::tr("декабря")};
    auto a = v.style.align, l = v.style.layout;
    int w = b.width, h = b.height;
    bool date = data.weekday >= 0 && data.weekday < 7 && data.month >= 1 && data.month <= 12;
    bool right = date && (l == "right" || l == "auto" || l.empty()) && w >= 210 && h >= 38,
         below = date && l == "below" && h >= 60;
    if (l != "date")
      text(data.localTime.empty() ? Text("--:--") : data.localTime,
           {b.x, b.y, right ? w * 58 / 100 : w, below ? h * 64 / 100 : h}, v.fontSize ? v.fontSize : 112, a, true);
    if (!date) {
      if (l == "date") text("—", b, 30);
      return;
    }
    char label[80];
    auto day = days[data.weekday];
    if (below || (l == "date" && h < 50)) {
      std::snprintf(label, sizeof(label), "%s, %d %s", day.data(), data.day, months[data.month]);
      text(label, below ? Rect{b.x, b.y + h * 69 / 100, w, h * 30 / 100} : b, 30, a);
    } else if (right || l == "date") {
      std::snprintf(label, sizeof(label), "%d %s", data.day, months[data.month]);
      int dw = right ? w * 38 / 100 : w;
      if (a.empty() && right) a = "right";
      text(day, {b.x + w - dw, b.y + h * 7 / 100, dw, h * 38 / 100}, 32, a);
      text(label, {b.x + w - dw, b.y + h * 55 / 100, dw, h * 38 / 100}, 32, a);
    }
  }
  void action(const WidgetView& v, Rect b, const ImageView* asset, const uint8_t* bits) {
    auto l = v.style.layout;
    bool label = v.style.title && l != "icon" && !v.label.empty();
    bool row = l == "horizontal" || (l.empty() && b.width * 5 > b.height * 8);
    int d = l == "text"
                ? 0
                : std::min(row && label ? b.width * 35 / 100 : b.width, row || !label ? b.height : b.height * 58 / 100);
    if (d) {
      Rect tile{b.x + (row && label ? 0 : (b.width - d) / 2), b.y + (!row && label ? 0 : (b.height - d) / 2), d, d};
      if (asset)
        s.image(tile, *asset, bits, !ink);
      else
        icon(v.style.symbol.empty() ? (v.kind == WidgetKind::page ? "next" : "app") : v.style.symbol, tile);
      if (row) {
        b.x += d + 6;
        b.width -= d + 6;
      } else {
        b.y += d + 4;
        b.height -= d + 4;
      }
    }
    if (label) text(v.label, b, v.fontSize ? v.fontSize : 28, v.style.align);
  }
  void media(const WidgetView& v, Rect b, bool reuseCover) {
    auto box = v.rect;
    int n = controlCount(box), h = controlHeight(box), y = box.y + box.height - h, cx = b.x + b.width / 2;
    const auto* m = data.online && !data.stale ? data.media : nullptr;
    const bool large = n == 6, progress = n >= 3 && m && m->duration > 0 && m->position >= 0;
    int bottom = y - 6;
    if (large && m && m->coverId[0]) {
      int d = std::min({240, b.width, (y - b.y) * 46 / 100});
      if (!reuseCover) s.image({cx - d / 2, b.y, d, d}, {128, 128, 2048}, m->cover.data(), !ink);
      b.y += d + 6;
    }
    if (!m && large) {
      int d = std::min(100, (bottom - b.y) / 3);
      icon("music", {cx - d / 2, b.y + (bottom - b.y - d) / 2 - 24, d, d});
      b.y += d + 18;
    }
    Text lines[3]{pocket::tr("Нет воспроизведения"), {}, {}};
    int count = 1;
    if (m) {
      if (m->title[0])
        lines[0] = m->title.data();
      else if (m->source[0])
        lines[0] = m->source.data();
      if (n >= 3 && m->artist[0]) lines[count++] = m->artist.data();
      if (large && m->title[0] && m->source[0]) lines[count++] = m->source.data();
    }
    int space = bottom - b.y - (progress ? 20 : 0), step = std::min(44, space / count);
    for (int i = 0; i < count; ++i)
      text(lines[i], {b.x, b.y + (space - step * count) / 2 + i * step, b.width, step - 3},
           i            ? 20
           : v.fontSize ? v.fontSize
                        : 30,
           v.style.align, false, i ? 15 : 20);
    if (progress) {
      meter({b.x, bottom - 14, b.width - (large ? 124 : 0), 10}, std::min(1.f, float(m->position) / m->duration),
            "solid");
      if (large) {
        char stamp[48];
        std::snprintf(stamp, sizeof(stamp), "%d:%02d / %d:%02d", m->position / 60, m->position % 60, m->duration / 60,
                      m->duration % 60);
        text(stamp, {b.x + b.width - 119, bottom - 19, 118, 18}, 15);
      }
    }
    Text ids[]{"prev", m && m->playing ? "pause" : "play", "next", "down", "mute", "up"};
    for (int i = 0; i < n; ++i) {
      int w = box.width / n, x = box.x + (2 * i + 1) * box.width / (2 * n),
          d = std::min({36, w * 66 / 100, h * 56 / 100});
      auto id = ids[i + (n == 2)];
      const auto vol = data.metrics[size_t(MetricKey::volume) - 1];
      bool number = id == "mute" && vol && data.online && !data.stale;
      if (number) {
        d = d * 72 / 100;
        char val[12];
        std::snprintf(val, sizeof(val), "%.0f%%", *vol);
        text(val, {x - w / 2, y + h / 2 + 5, w, 14}, 14);
      }
      icon(id, {x - d / 2, y + (h - d) / 2 - (number ? 8 : 0), d, d});
    }
  }
  void metric(const WidgetView& v, Rect b) {
    auto st = v.style;
    auto sample = reading(data, v);
    if (v.metric == MetricKey::readerBattery) sample = data.battery.percent;
    const auto unit = metricUnit(v.metric);
    const auto fraction = [&](double value) { return float(std::clamp((value - st.min) / (st.max - st.min), 0., 1.)); };
    const auto value = [&](MetricKey k) { return data.metrics[size_t(k) - 1]; };
    char label[96] = "—";
    if (sample) {
      const char* suffix[]{"%", pocket::tr(" ГиБ"), pocket::tr(" МиБ/с"), "", "", "", pocket::tr(" МГц"), " °C", pocket::tr(" Вт"), pocket::tr(" об/мин")};
      auto fmt = unit == MetricUnit::gib || unit == MetricUnit::mibPerSecond || unit == MetricUnit::watts ||
                         unit == MetricUnit::celsius
                     ? "%.1f%s"
                     : "%.0f%s";
      std::snprintf(label, sizeof(label), fmt, *sample, st.units ? suffix[int(unit)] : "");
      if (unit == MetricUnit::minutes && st.units) {
        auto t = static_cast<unsigned long long>(*sample);
        if (t >= 1440)
          std::snprintf(label, sizeof(label), pocket::tr("%llu д %02llu:%02llu"), t / 1440, t / 60 % 24, t % 60);
        else
          std::snprintf(label, sizeof(label), "%02llu:%02llu", t / 60, t % 60);
      }
      if (unit == MetricUnit::link) std::snprintf(label, sizeof(label), "%s", *sample ? pocket::tr("Подключено") : pocket::tr("Отключено"));
      if (unit == MetricUnit::power)
        std::snprintf(label, sizeof(label), "%s", *sample == 2 ? pocket::tr("Заряжается") : *sample ? pocket::tr("От сети") : pocket::tr("От батареи"));
    }
    auto used = value(MetricKey::ramUsed), total = value(MetricKey::ramTotal);
    if (v.metric == MetricKey::ram && used && total && (st.layout == "absolute" || st.layout == "both")) {
      char extra[24] = "";
      if (st.layout == "both" && sample) std::snprintf(extra, sizeof(extra), " · %.0f%s", *sample, st.units ? "%" : "");
      std::snprintf(label, sizeof(label), "%.0f / %.0f%s%s", *used, *total, st.units ? pocket::tr(" ГБ") : "", extra);
    }
    int x = b.x, y = b.y, w = b.width, h = b.height;
    bool title = st.title && !v.label.empty();
    if (v.kind == WidgetKind::gauge) {
      auto temp = v.metric == MetricKey::cpu   ? value(MetricKey::cpuTemperature)
                  : v.metric == MetricKey::gpu ? value(MetricKey::radeonTemperature)
                                               : std::nullopt;
      int band = h >= 90 ? std::min(40, h / 5) : 0, top = title ? band : 0, bottom = temp ? band : 0;
      if (top) caption(v.label, st.symbol, {x, y, w, top}, 26, st.align);
      if (bottom) {
        char t[24];
        std::snprintf(t, sizeof(t), "%.0f%s", *temp, st.units ? "°C" : "");
        int area = std::min(w, 132);
        caption(t, "thermometer", {x + (w - area) / 2, y + h - bottom, area, bottom}, 28, {});
      }
      int d = std::min(w, h - top - bottom) - 6, cx = x + w / 2, cy = y + (h + top - bottom) / 2;
      gauge(cx, cy, d, sample ? fraction(*sample) : 0);
      text(label, {cx - d * 37 / 100, cy - d * 29 / 100, d * 74 / 100, d * 58 / 100},
           v.fontSize ? v.fontSize : d * 34 / 100, {}, true);
    } else if (v.kind == WidgetKind::progress || v.kind == WidgetKind::history) {
      bool split = title && w >= 130, graph = v.kind == WidgetKind::history, bar = h >= 34 && w >= 28;
      int band = bar ? h * (graph ? 48 : 56) / 100 : h;
      if (split) caption(v.label, st.symbol, {x, y, w * 48 / 100, band}, 30, "left");
      text(label, {x + (split ? w * 49 / 100 : 0), y, split ? w / 2 : w, band}, v.fontSize ? v.fontSize : 30,
           st.align.empty() && split ? "right" : st.align, true);
      if (!bar) return;
      if (graph) {
        if (!data.history || v.metric >= MetricKey::logicalCPU) return;
        const auto& row = (*data.history)[size_t(v.metric) - 1];
        for (int i = 1; i < 32; ++i) {
          if (!std::isfinite(row[i - 1]) || !std::isfinite(row[i])) continue;
          int x1 = (i - 1) * (w - 2) / 31, x2 = i * (w - 2) / 31;
          int y1 = int(fraction(row[i - 1]) * (h - band - 2)), y2 = int(fraction(row[i]) * (h - band - 2));
          int n = std::max({1, x2 - x1, std::abs(y1 - y2)});
          for (int j = 0; j <= n; ++j)
            s.fill({x + x1 + (x2 - x1) * j / n, y + h - 2 - y1 - (y2 - y1) * j / n, 2, 2}, ink);
        }
      } else if (sample) {
        int t = std::min(20, h / 4);
        meter({x, y + h * 8 / 10 - t / 2, w, t}, fraction(*sample), st.layout);
      }
    } else {
      int band = title && h >= 40 ? std::min(40, h * 38 / 100) : 0;
      if (band) caption(v.label, st.symbol, {x, y, w, band}, 24, st.align);
      text(label, {x, y + band, w, h - band - 2}, v.fontSize ? v.fontSize : 48, st.align, true);
    }
  }
  void chrome(const PageView& page, int width, int height, int index, int count, bool top, bool bottom) {
    bool small = page.island == "compact";
    int mask = page.indicators;
    if (!data.battery.charging.value_or(false)) mask &= 15;
    if (top && mask && (small || page.island == "full")) {
      int h = small ? eink::compactHeight : eink::islandHeight;
      int sizes[]{30, 32, 48, 32, 16}, w = -12;
      for (int i = 0; i < 5; ++i)
        if (mask & (1 << i)) w += sizes[i] + 12;
      auto scale = [small](int v) { return small ? v * 3 / 4 : v; };
      int span = std::max(small ? eink::compactWidth : eink::islandWidth, scale(w) + 80);
      for (int j = 0; j < h; ++j) {
        // Tangent to both horizontal edges, with a concave shoulder.
        float t = (j + .5f) / h;
        int dx = int(17 * (1 + (t < .5f ? -1 : 1) * (1 - std::sqrt(1 - std::abs(2 * t - 1)))) + .5f);
        s.fill({(width - span) / 2 + dx, j, span - 2 * dx, 1});
      }
      int x = (width - scale(w)) / 2;
      ink = false;
      for (int i : {0, 1, 3, 2, 4}) {
        if (!(mask & (1 << i))) continue;
        int d = scale(sizes[i]);
        if (i == 2) {
          char val[12] = "—";
          if (data.battery.percent) std::snprintf(val, sizeof(val), "%u%%", unsigned(*data.battery.percent));
          text(val, {x, scale(8), d, scale(22)}, scale(23), {}, true);
        } else if (i == 3) {
          rounded({x, scale(10), scale(31), scale(18)}, 3, false);
          rounded({x + 2, scale(10) + 2, scale(31) - 4, scale(18) - 4}, 2, true);
          rounded({x + scale(31), scale(15), 3, scale(8)}, 1, false);
          if (data.battery.percent)
            rounded({x + scale(4), scale(14), scale(23) * (*data.battery.percent) / 100, scale(10)}, 1, false);
        } else
          icon(i == 0   ? (data.wifi ? "wifi" : "offline")
               : i == 1 ? (data.online ? "pc" : "disconnected")
                        : "charge",
               {x, scale(19) - d / 2, d, d});
        x += d + scale(12);
      }
      ink = true;
    }
    if (bottom && page.dots) {
      int x = (width - eink::pagePill - (count - 1) * (eink::pageDot + 10)) / 2;
      for (int i = 0; i < count; ++i) {
        int w = i == index ? eink::pagePill : eink::pageDot, h = i == index ? 12 : eink::pageDot;
        rounded({x, height - 16 - h / 2, w, h}, h / 2, true);
        x += w + 10;
      }
    }
    if (bottom) {
      auto message = data.notice;
      if (data.stale) message = pocket::tr("Устарело");
      if (data.mock || data.sampleMock) message = "Mock Mode";
      text(message, {6, height - 30, (width - eink::pagePill - count * 19) / 2 - 12, 26}, 15, "left");
    }
  }

 public:
  Dashboard(Screen& screen, const ScreenReadings& d) : s(screen), data(d) {}
  bool render(const Profile& profile, const PageView& page, size_t index, uint8_t* scratch, size_t capacity) {
    int width = logicalWidth(profile.orientation()), height = logicalHeight(profile.orientation());
    bool top = true, bottom = true;
    // Incremental frames reuse the same physical framebuffer only while the page is unchanged.
    struct Cache {
      uint32_t drawn = 0;
      std::array<char, 81> cover{};
    };
    static std::array<Cache, 32> cache{};
    if (data.nextRefresh) *data.nextRefresh = 0;
    bool reuse = data.incremental;
    for (size_t i = 0; i < page.widgetCount; ++i) {
      auto b = profile.widget(index, i)->rect;
      if (b.y < (page.island == "compact" ? eink::compactHeight : eink::islandHeight)) top = false;
      if (b.y + b.height > height - 32) bottom = false;
      for (size_t j = 0; reuse && j < i; ++j) {
        auto a = profile.widget(index, j)->rect;
        if (a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height) reuse = false;
      }
    }
    if (!reuse)
      s.fill({0, 0, width, height}, false);
    else {
      if (top) s.fill({0, 0, width, page.island == "compact" ? eink::compactHeight : eink::islandHeight}, false);
      if (bottom) s.fill({0, height - 32, width, 32}, false);
    }
    chrome(page, width, height, int(index), int(profile.pageCount()), top, bottom);
    for (size_t i = 0; i < page.widgetCount; ++i) {
      const auto v = *profile.widget(index, i);
      auto b = v.rect;
      auto st = v.style;
      auto k = v.kind;
      auto& c = cache[i];
      if (reuse && (k == WidgetKind::text || k == WidgetKind::action || k == WidgetKind::page ||
                    k == WidgetKind::clock || k == WidgetKind::image || k == WidgetKind::separator))
        continue;
      if (reuse && data.now - c.drawn < uint32_t(st.interval)) {
        const uint32_t remaining = uint32_t(st.interval) - (data.now - c.drawn);
        if (data.nextRefresh && (!*data.nextRefresh || remaining < *data.nextRefresh)) *data.nextRefresh = remaining;
        continue;
      }
      c.drawn = data.now;
      auto id = k == WidgetKind::image ? v.target : v.icon;
      std::optional<ImageView> asset;
      if (!id.empty()) {
        asset = profile.image(id);
        if (!asset || !profile.decodeImage(id, scratch, capacity)) return false;
      }
      if (k == WidgetKind::image) {
        s.image(b, *asset, scratch);
        continue;
      }
      if (k == WidgetKind::separator) {
        s.fill({b.x, b.y + b.height / 2, b.width, std::max(1, st.stroke)});
        continue;
      }
      Text card = st.card.empty() ? page.theme : st.card;
      if (card.empty()) card = k == WidgetKind::clock || k == WidgetKind::text ? "plain" : "outline";
      ink = card != "black";
      int pad = std::min({b.width / 10, b.height / 10,
                          st.density == "compact" ? 6
                          : st.density == "airy"  ? 20
                                                  : eink::dashboardPad});
      Rect r = inset(b, pad);
      bool cover = k == WidgetKind::media && controlCount(b) == 6 && data.online && !data.stale && data.media &&
                   data.media->coverId[0];
      bool keep = reuse && cover && c.cover == data.media->coverId;
      if (cover)
        c.cover = data.media->coverId;
      else
        c.cover.fill(0);
      if (keep) {
        int d = std::min({240, r.width, (b.height - controlHeight(b) - pad) * 46 / 100});
        s.fill({r.x, r.y + d, r.width, r.height - d}, !ink);
      } else {
        if (reuse) s.fill(b, false);
        int radius = card == "pill" ? std::min(b.width, b.height) / 2 : st.radius;
        if (!ink)
          rounded(b, radius, true);
        else if (card != "plain" && st.stroke) {
          rounded(b, radius, true);
          rounded(inset(b, st.stroke), std::max(0, radius - st.stroke), false);
        }
      }
      if (k == WidgetKind::clock)
        clock(v, r);
      else if (k == WidgetKind::media)
        media(v, r, keep);
      else if (k == WidgetKind::action || k == WidgetKind::page)
        action(v, r, asset ? &*asset : nullptr, scratch);
      else if (k == WidgetKind::text || k == WidgetKind::status)
        text(k == WidgetKind::text ? v.label
             : data.online         ? pocket::tr("На связи")
                                   : pocket::tr("Нет связи"),
             r, v.fontSize ? v.fontSize : 32, st.align);
      else
        metric(v, r);
    }
    return true;
  }
};
