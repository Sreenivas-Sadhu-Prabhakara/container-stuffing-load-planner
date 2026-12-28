/* Container Stuffing & Load Planner — the local interface.
 *
 * Every rule and every sum lives in the Go package behind /api. This file
 * reads the answers and draws them. Numbers typed here are sent as the text
 * that was typed; the server reads them, so there is one parser and it is the
 * tested one. Everything is built with createElement and textContent, never
 * innerHTML, and no element carries a style attribute (the page's policy
 * would drop it without a word). */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function byId(id) { return document.getElementById(id); }
  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function flash(msg, level) {
    var b = byId("flash");
    b.textContent = msg || "";
    if (level) b.setAttribute("data-level", level); else b.removeAttribute("data-level");
    b.hidden = !msg;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    return fetch(path, opt).then(function (res) {
      var type = res.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!res.ok) throw new Error("the tool answered " + res.status);
        return res.blob();
      }
      return res.json().then(function (p) {
        if (!res.ok) {
          var e = new Error((p && p.error) || (p && p.fieldErrors ? "some figures could not be read — they are marked" : "the tool answered " + res.status));
          e.payload = p;
          throw e;
        }
        return p;
      });
    });
  }

  /* Integers only: these format counts, grams and cubic millimetres the
     server already worked out. No currency arithmetic happens here. */
  function group(n) {
    var s = String(Math.abs(n)), out = "";
    while (s.length > 3) { out = "," + s.slice(-3) + out; s = s.slice(0, -3); }
    return (n < 0 ? "-" : "") + s + out;
  }
  function kg(g) {
    var neg = g < 0; g = Math.abs(g);
    var whole = Math.floor(g / 1000), r = g % 1000, s = group(whole);
    if (r) s += "." + String(r).padStart(3, "0").replace(/0+$/, "");
    return (neg ? "-" : "") + s + " kg";
  }
  function cbm(mm3) {
    var milli = Math.floor((mm3 + 500000) / 1000000);
    return group(Math.floor(milli / 1000)) + "." + String(milli % 1000).padStart(3, "0") + " m³";
  }
  function pct(bp) { return Math.floor(bp / 100) + "." + String(bp % 100).padStart(2, "0") + "%"; }
  var SYMBOL = { INR: "₹", PHP: "₱", USD: "$" };
  function money(minor, cur) {
    return (SYMBOL[cur] || cur + " ") + group(Math.floor(minor / 100)) + "." + String(minor % 100).padStart(2, "0");
  }
  function plainKg(g) { var s = String(Math.floor(g / 1000)), r = g % 1000; return r ? s + "." + String(r).padStart(3, "0").replace(/0+$/, "") : s; }
  function plainMoney(m) { if (!m) return ""; var r = m % 100; return String(Math.floor(m / 100)) + (r ? "." + String(r).padStart(2, "0") : ""); }

  /* ---------- state ---------- */

  var state = null;     // /api/state
  var last = null;      // the last plan response
  var lastReq = null;   // the request that produced it
  var editingJob = "";  // id of the saved job last opened, if any

  function specFor(code) {
    var list = state ? state.settings.containers : [];
    for (var i = 0; i < list.length; i++) if (list[i].code === code) return list[i];
    return null;
  }
  function labelFor(code) { var s = specFor(code); return s ? s.label : code; }
  function mixText(counts) {
    return Object.keys(counts).filter(function (c) { return counts[c] > 0; })
      .map(function (c) { return counts[c] + " × " + labelFor(c); }).join(" + ");
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
    });
    byId("panel-plan").hidden = name !== "plan";
    byId("panel-plan-result").hidden = name !== "plan" || !last || isStale();
    byId("panel-load").hidden = name !== "load";
    byId("panel-containers").hidden = name !== "containers";
    byId("panel-jobs").hidden = name !== "jobs";
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { flash(""); show(b.getAttribute("data-tab")); }); });
  function currentTab() {
    for (var i = 0; i < tabs.length; i++) if (tabs[i].getAttribute("aria-pressed") === "true") return tabs[i].getAttribute("data-tab");
    return "plan";
  }

  /* ---------- the plan form ---------- */

  var TEXT = ["cartonL", "cartonW", "cartonH", "grossKg", "netKg", "unitsPer", "maxStack", "orderUnits", "dunnageKg",
    "palletL", "palletW", "palletH", "palletKg", "palletMaxH", "palletMaxKg"];
  var BOOL = ["upright", "usePallets", "doubleStack"];

  function readRaw() {
    var raw = { cartonUnit: byId("cartonUnit").value };
    TEXT.forEach(function (f) { raw[f] = byId(f).value; });
    BOOL.forEach(function (f) { raw[f] = byId(f).checked; });
    return raw;
  }
  function fillRaw(raw) {
    TEXT.forEach(function (f) { byId(f).value = raw[f] || ""; });
    BOOL.forEach(function (f) { byId(f).checked = !!raw[f]; });
    byId("cartonUnit").value = raw.cartonUnit === "cm" ? "cm" : "mm";
    byId("pallet-fields").hidden = !byId("usePallets").checked;
  }

  function clearErrors(form) {
    Array.prototype.forEach.call(form.querySelectorAll(".err"), function (n) { n.remove(); });
    Array.prototype.forEach.call(form.querySelectorAll("[aria-invalid]"), function (n) { n.removeAttribute("aria-invalid"); n.removeAttribute("aria-describedby"); });
  }
  function markErrors(list, idFor) {
    var first = null;
    (list || []).forEach(function (e) {
      var input = byId(idFor(e.field));
      var msg = el("span", "err", e.message);
      if (input) {
        msg.id = input.id + "-err";
        input.setAttribute("aria-invalid", "true");
        input.setAttribute("aria-describedby", msg.id);
        input.closest(".field").appendChild(msg);
        if (!first) first = input;
      } else {
        flash(e.message, "bad");
      }
    });
    if (first) first.focus();
  }

  function isStale() { return !!last && byId("stale").hidden === false; }
  function markStale() {
    if (!last) return;
    byId("stale").hidden = false;
    byId("panel-plan-result").hidden = true;
    byId("load-body").hidden = true;
    byId("load-empty").hidden = false;
    byId("load-empty").textContent = "The figures under Plan a load have changed. Work it out again before using a load plan.";
  }
  byId("plan-form").addEventListener("input", markStale);
  byId("plan-form").addEventListener("change", markStale);

  byId("usePallets").addEventListener("change", function () { byId("pallet-fields").hidden = !this.checked; });
  byId("palletPreset").addEventListener("change", function () {
    var code = this.value;
    (state ? state.pallets : []).forEach(function (p) {
      if (p.code === code) { byId("palletL").value = p.l; byId("palletW").value = p.w; }
    });
  });

  byId("plan-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    editingJob = "";
    plan({ raw: readRaw(), counts: {} }, "plan");
  });
  byId("clear-form").addEventListener("click", function () {
    fillRaw({});
    byId("palletPreset").value = "";
    editingJob = "";
    markStale();
  });

  function plan(req, tab) {
    clearErrors(byId("plan-form"));
    flash("");
    return api("POST", "/api/plan", req).then(function (out) {
      last = out; lastReq = req;
      byId("stale").hidden = true;
      drawResult();
      drawLoad();
      show(tab);
      if (out.planError) flash(out.planError, "bad");
    }).catch(function (err) {
      if (err.payload && err.payload.fieldErrors) {
        show("plan");
        markErrors(err.payload.fieldErrors, function (f) { return f; });
        flash("Nothing was worked out: fix the figures marked below.", "bad");
        return;
      }
      fail(err);
    });
  }

  /* ---------- results: what each container takes ---------- */

  function draftBanner(reasons) {
    var box = el("div", "draft");
    box.appendChild(el("strong", "stamp", "DRAFT"));
    box.appendChild(document.createTextNode("These figures rest on container sizes and weights you have not confirmed."));
    var ul = el("ul");
    reasons.forEach(function (r) { ul.appendChild(el("li", "", r)); });
    box.appendChild(ul);
    return box;
  }

  function row(dl, k, v) { dl.appendChild(el("dt", "", k)); dl.appendChild(el("dd", "", v)); }

  function drawResult() {
    var out = last, units = out.input.carton.units;
    var banner = byId("draft-banner"); clear(banner);
    var unconfirmed = out.settings.containers.filter(function (c) { return c.enabled && !c.confirmed; });
    if (unconfirmed.length) {
      banner.appendChild(draftBanner(unconfirmed.map(function (c) { return c.label + ": typical figures, not confirmed against your container"; })));
    }
    var box = byId("fits"); clear(box);
    out.fits.forEach(function (f, i) {
      var on = out.enabled[i];
      var card = el("article", "fit" + (on ? "" : " off") + (f.cartons === 0 ? " none" : ""));
      var h = el("h3", "", f.label);
      card.appendChild(h);
      var big = el("p", "big", group(f.cartons));
      big.appendChild(el("small", "", " cartons"));
      card.appendChild(big);
      var chipCls = f.binding === "weight" ? "weight" : f.binding === "none fit" ? "bad" : "space";
      card.appendChild(el("span", "chip " + chipCls, f.binding === "none fit" ? "none fit" : "limited by " + f.binding));
      if (!on) card.appendChild(el("p", "msg", "Switched off under Containers & limits: not offered in mixes."));
      var dl = el("dl");
      row(dl, "Units", group(f.cartons * units));
      row(dl, "By space", group(f.spaceCartons));
      row(dl, "By weight", group(f.weightCartons));
      row(dl, "Volume ÷ carton (unreachable)", group(f.volumeCeiling));
      row(dl, "Inside volume filled", pct(f.fillBP));
      if (f.pallets) {
        row(dl, "Pallets", f.palletsUsed + " of " + f.pallets.positions + " positions");
        row(dl, "Per pallet", f.pallets.perPallet + " (" + f.pallets.layer.count + " × " + f.pallets.layers + " layers)");
      }
      row(dl, "Est. gross (not a VGM)", kg(f.estGrossG));
      row(dl, "Gross limit", kg(f.limitG));
      card.appendChild(dl);
      card.appendChild(el("p", "msg", "Limit: " + f.limitFrom + (out.settings.marginG ? ", less your margin of " + kg(out.settings.marginG) : "") + "."));
      f.problems.forEach(function (p) { card.appendChild(el("p", "msg bad", p)); });
      f.notes.forEach(function (n) { card.appendChild(el("p", "msg", n)); });
      box.appendChild(card);
    });

    byId("combo-why").textContent = out.comboError ? out.comboError : out.comboWhy + ". A mix leaves out any container the order would not reach.";
    var cb = byId("combos"); clear(cb);
    if (out.combos.length) {
      var wrap = el("div", "tablewrap"); wrap.tabIndex = 0; wrap.setAttribute("role", "region"); wrap.setAttribute("aria-label", "Container mixes");
      var t = el("table", "breakdown combos stack");
      var head = el("thead"), hr = el("tr");
      var costHead = out.combos[0].basis === "freight" ? "Freight" : "Inside volume hired";
      ["Mix", "Containers", "Carries", "Spare room", costHead, "Choose"].forEach(function (c, j) { hr.appendChild(el("th", j > 0 && j < 5 ? "num" : j === 5 ? "act" : "", c)); });
      head.appendChild(hr); t.appendChild(head);
      var body = el("tbody");
      out.combos.forEach(function (c) {
        var tr = el("tr", same(c.counts, out.chosen) ? "chosen" : "");
        function td(label, text, cls) { var d = el("td", cls || "", text); d.setAttribute("data-label", label); tr.appendChild(d); return d; }
        td("Mix", mixText(c.counts));
        td("Containers", c.containers, "num");
        td("Carries", group(c.capacity) + " cartons", "num");
        td("Spare room", group(c.spare) + " cartons", "num");
        td(costHead, c.basis === "freight" ? money(c.cost, out.settings.currency) : cbm(c.cost), "num");
        var act = td("", "", "act");
        var b = el("button", "small", same(c.counts, out.chosen) ? "In the load plan" : "Use this mix");
        b.type = "button";
        b.setAttribute("aria-label", "Use " + mixText(c.counts));
        b.addEventListener("click", function () { plan({ raw: lastReq.raw, counts: c.counts }, "load"); });
        act.appendChild(b);
        body.appendChild(tr);
      });
      t.appendChild(body); wrap.appendChild(t); cb.appendChild(wrap);
    } else if (!out.comboError) {
      cb.appendChild(el("p", "empty", "No container type takes this carton — see the reasons above."));
    }

    var form = byId("choose-form"); clear(form);
    out.settings.containers.forEach(function (c) {
      if (!c.enabled) return;
      var f = el("div", "field");
      var lab = el("label", "", c.label); lab.htmlFor = "n-" + c.code;
      var inp = el("input"); inp.type = "text"; inp.inputMode = "numeric"; inp.id = "n-" + c.code; inp.autocomplete = "off";
      inp.value = out.chosen[c.code] || "0";
      f.appendChild(lab); f.appendChild(inp); form.appendChild(f);
    });
    var go = el("button", "btn ghost", "Plan with these"); go.type = "submit";
    form.appendChild(go);
  }

  function same(a, b) {
    var ka = Object.keys(a).filter(function (k) { return a[k]; }), kb = Object.keys(b || {}).filter(function (k) { return b[k]; });
    if (ka.length !== kb.length) return false;
    return ka.every(function (k) { return a[k] === b[k]; });
  }

  byId("choose-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var counts = {}, bad = "";
    state.settings.containers.forEach(function (c) {
      var inp = byId("n-" + c.code);
      if (!inp) return;
      var v = inp.value.trim();
      if (!/^[0-9]{1,3}$/.test(v)) { bad = c.label + ": \"" + inp.value + "\" is not a whole number of containers"; return; }
      if (+v > 0) counts[c.code] = +v;
    });
    if (bad) { flash(bad, "bad"); return; }
    if (!Object.keys(counts).length) { flash("Choose at least one container.", "bad"); return; }
    plan({ raw: lastReq.raw, counts: counts }, "load");
  });

  /* ---------- the load plan ---------- */

  var SVGNS = "http://www.w3.org/2000/svg";
  function svg(w, h, label) {
    var s = document.createElementNS(SVGNS, "svg");
    s.setAttribute("viewBox", "0 0 " + w + " " + h);
    s.setAttribute("role", "img");
    s.setAttribute("aria-label", label);
    return s;
  }
  function rect(parent, x, y, w, h, cls) {
    var r = document.createElementNS(SVGNS, "rect");
    r.setAttribute("x", x); r.setAttribute("y", y); r.setAttribute("width", w); r.setAttribute("height", h);
    r.setAttribute("class", cls);
    parent.appendChild(r);
  }
  function line(parent, x1, y1, x2, y2, cls) {
    var l = document.createElementNS(SVGNS, "line");
    l.setAttribute("x1", x1); l.setAttribute("y1", y1); l.setAttribute("x2", x2); l.setAttribute("y2", y2);
    l.setAttribute("class", cls);
    parent.appendChild(l);
  }
  function figure(s, caption) {
    var f = el("figure", "draw"); f.appendChild(s); f.appendChild(el("figcaption", "", caption)); return f;
  }

  // A pattern drawn upright: y grows downward on screen, so height is flipped.
  function drawPattern(p, label, filled) {
    var s = svg(p.w, p.h, label);
    rect(s, 0, 0, p.w, p.h, "shell");
    p.rects.forEach(function (r, i) {
      var cls = i < filled ? (r.w === p.rects[0].w ? "on" : "alt") : "off";
      rect(s, r.x, p.h - r.y - r.h, r.w, r.h, cls);
    });
    return s;
  }

  function floorSteps(fit, cartons, ol) {
    var left = cartons, at = 0, segments = [];
    fit.walls.forEach(function (u) {
      var w = u.wall, per = w.face.count;
      var full = Math.min(u.walls, Math.floor(left / per));
      if (full > 0) {
        var how = w.nAcross ? w.nAcross + " across × " + w.nUp + " high, the carton's " + w.depth + " mm side along the container, " + w.across + " mm across, " + w.up + " mm upright"
          : "in the mixed pattern drawn for the " + w.depth + " mm deep walls";
        ol.appendChild(el("li", "", "Load " + full + " wall" + (full > 1 ? "s" : "") + " of " + per + " cartons: " + how + "."));
      }
      for (var i = 0; i < u.walls; i++) {
        var cls = i < full ? "on" : (i === full && left - full * per > 0) ? "part" : "off";
        segments.push({ x: at, d: w.depth, cls: cls });
        at += w.depth;
      }
      left -= full * per;
      if (left > 0 && full < u.walls) {
        ol.appendChild(el("li", "", "Then one part wall of " + left + " cartons, built from the floor up and secured against the door end."));
        left = 0;
      }
    });
    if (cartons === fit.cartons && fit.spareLength > 0) ol.appendChild(el("li", "", fit.spareLength + " mm of length is left at the door, on top of the " + state.settings.allowance.l + " mm allowance."));
    return segments;
  }

  function drawLoad() {
    var out = last, p = out.plan;
    byId("load-empty").hidden = !!p;
    byId("load-body").hidden = !p;
    if (!p) { byId("load-empty").textContent = out.planError || "Work out a load under Plan a load first."; return; }
    var d = byId("load-draft"); clear(d);
    if (p.draft) d.appendChild(draftBanner(p.draftReasons));
    byId("load-title").textContent = "Load plan — " + mixText(out.chosen) + (out.combos.length && same(out.chosen, out.combos[0].counts) ? " (the top-ranked mix)" : " (your choice)");

    var sum = byId("load-summary"); clear(sum);
    var tiles = el("div", "summary");
    function tile(label, value, cls) { var c = el("div", "c " + (cls || "")); c.appendChild(el("div", "n", value)); c.appendChild(el("div", "l", label)); tiles.appendChild(c); }
    tile("Units that ship", group(p.unitsShipped) + " of " + group(p.unitsOrdered), "key");
    tile("Cartons that ship", group(p.cartonsShipped) + " of " + group(p.cartonsNeeded), "key");
    if (p.shortUnits > 0) tile("Units left behind", group(p.shortUnits), "bad");
    tile("Spare room", group(p.spareCartons) + " cartons");
    tile("Volume", cbm(p.volumeMM3));
    tile("Net weight", p.netKnown ? kg(p.netG) : "not given");
    tile("Cartons' gross", kg(p.cargoG));
    sum.appendChild(tiles);

    var w = byId("load-warnings"); clear(w);
    if (p.warnings.length) {
      var ul = el("ul", "warnings");
      p.warnings.forEach(function (x) { ul.appendChild(el("li", "", x)); });
      w.appendChild(ul);
    }

    var box = byId("load-containers"); clear(box);
    p.loads.forEach(function (l) {
      var fit = null;
      out.fits.forEach(function (f) { if (f.code === l.code) fit = f; });
      var b = el("div", "box");
      b.appendChild(el("h3", "", "Container " + l.seq + " — " + l.label + (l.confirmed ? "" : " · DRAFT figures")));
      var meta = el("p", "meta");
      meta.appendChild(document.createTextNode(l.cartons ? "Cartons " + l.firstCarton + "–" + l.lastCarton + ": " : ""));
      meta.appendChild(el("b", "", group(l.cartons) + " cartons, " + group(l.units) + " units"));
      meta.appendChild(document.createTextNode(" · " + cbm(l.volumeMM3) + " · " + pct(l.fillBP) + " of the inside volume"));
      b.appendChild(meta);
      var g = el("p", "meta");
      g.appendChild(document.createTextNode("Estimated gross mass "));
      g.appendChild(el("b", "", kg(l.estGrossG)));
      g.appendChild(document.createTextNode(" (tare + dunnage + pallets + cartons; not a VGM) against a limit of " + kg(l.limitG) + " — "));
      g.appendChild(el(l.headroomG < 0 ? "span" : "b", l.headroomG < 0 ? "over" : "", l.headroomG < 0 ? kg(-l.headroomG) + " over" : kg(l.headroomG) + " to spare"));
      b.appendChild(g);
      var ol = el("ol");
      var drawings = el("div", "drawings");
      var U = fit.usable;
      if (fit.walls && fit.walls.length) {
        var segs = floorSteps(fit, l.cartons, ol);
        var top = svg(U[0], U[1], "Top view of the container floor, front end left, door right, " + segs.length + " walls");
        rect(top, 0, 0, U[0], U[1], "shell");
        segs.forEach(function (s) { rect(top, s.x, 0, s.d, U[1], s.cls); });
        line(top, U[0], 0, U[0], U[1], "door");
        drawings.appendChild(figure(top, "Top view: walls from the front end (left) to the door (right). Dashed = not loaded, amber = part wall."));
        fit.walls.forEach(function (u) { // every wall type: a mixed one is only buildable from its drawing
          var f = u.wall.face;
          drawings.appendChild(figure(drawPattern(f, "Face of one full " + u.wall.depth + " mm deep wall, " + f.count + " cartons", f.count),
            (fit.walls.length > 1 ? "A full " + u.wall.depth + " mm deep wall" : "One full wall") + " seen from the door: " + f.count + " cartons."));
        });
      } else if (fit.pallets) {
        var pl = fit.pallets, perFloor = pl.floor.count;
        var used = l.pallets, spots = Math.ceil(used / pl.tiers), lastOn = l.cartons % pl.perPallet;
        ol.appendChild(el("li", "", "Build " + used + " pallet" + (used === 1 ? "" : "s") + " of " + pl.perPallet + " cartons: " + pl.layer.count + " per layer × " + pl.layers + " layers, the carton's " + pl.vertical + " mm side upright, " + pl.unitHeight + " mm tall loaded, nothing over the deck edge."));
        if (lastOn) ol.appendChild(el("li", "", "The last pallet carries " + lastOn + " cartons."));
        ol.appendChild(el("li", "", "Stand them " + (pl.tiers === 2 ? "two high" : "one high") + " in " + spots + " of the " + perFloor + " floor positions drawn, front end first."));
        var fl = pl.floor;
        var top2 = svg(fl.w, fl.h, "Top view of the container floor with " + perFloor + " pallet positions");
        rect(top2, 0, 0, fl.w, fl.h, "shell");
        fl.rects.forEach(function (r, i) { rect(top2, r.x, fl.h - r.y - r.h, r.w, r.h, i < spots ? "on" : "off"); });
        line(top2, fl.w, 0, fl.w, fl.h, "door");
        drawings.appendChild(figure(top2, "Top view: pallet positions, front end left, door right. Dashed = empty."));
        drawings.appendChild(figure(drawPattern(pl.layer, "One layer on the pallet, " + pl.layer.count + " cartons", pl.layer.count), "One layer on the " + out.input.pallet.l + " × " + out.input.pallet.w + " mm deck."));
      }
      b.appendChild(ol);
      b.appendChild(drawings);
      box.appendChild(b);
    });

    var t = byId("packing"); clear(t);
    t.className = "breakdown packing stack";
    var head = el("thead"), hr = el("tr");
    var cols = ["Container", "Carton nos.", "Cartons", "Units", "Net", "Cartons' gross", "Pallets", "Volume", "Est. gross (not a VGM)"];
    cols.forEach(function (c, j) { hr.appendChild(el("th", j > 1 ? "num" : "", c)); });
    head.appendChild(hr); t.appendChild(head);
    var body = el("tbody");
    function addRow(cells, cls) {
      var tr = el("tr", cls || "");
      cells.forEach(function (c, j) { var td = el("td", j > 1 ? "num" : "", c); td.setAttribute("data-label", cols[j]); tr.appendChild(td); });
      body.appendChild(tr);
    }
    p.loads.forEach(function (l) {
      addRow([l.seq + " · " + l.code, l.cartons ? l.firstCarton + "–" + l.lastCarton : "—", group(l.cartons), group(l.units),
        p.netKnown ? kg(l.netG) : "not given", kg(l.cargoG), String(l.pallets), cbm(l.volumeMM3), kg(l.estGrossG)]);
    });
    addRow(["Total", "", group(p.cartonsShipped), group(p.unitsShipped), p.netKnown ? kg(p.netG) : "not given", kg(p.cargoG), "", cbm(p.volumeMM3), kg(p.estGrossG)], "total");
    t.appendChild(body);
    byId("vgm-note").textContent = "Not a verified gross mass. " + out.vgmRule;
  }

  byId("print").addEventListener("click", function () { show("load"); window.print(); });
  byId("csv").addEventListener("click", function () {
    if (!lastReq || isStale()) { flash("Work the plan out again first: the figures have changed.", "bad"); return; }
    api("POST", "/api/plan.csv", { raw: lastReq.raw, counts: last.chosen }).then(function (blob) {
      var a = el("a"); a.href = URL.createObjectURL(blob); a.download = "load-plan.csv";
      document.body.appendChild(a); a.click(); a.remove();
      setTimeout(function () { URL.revokeObjectURL(a.href); }, 1000);
      flash("Saved load-plan.csv" + (last.plan && last.plan.draft ? " — stamped DRAFT, as the container figures are not confirmed." : "."), "ok");
    }).catch(fail);
  });
  byId("save-job").addEventListener("click", function () {
    if (!lastReq || isStale()) { flash("Work the plan out again first: the figures have changed.", "bad"); return; }
    var name = byId("jobName").value.trim();
    if (!name) { flash("Give the job a name first.", "bad"); byId("jobName").focus(); return; }
    api("POST", "/api/jobs", { id: editingJob, name: name, raw: lastReq.raw, counts: last.chosen }).then(function (r) {
      editingJob = r.id;
      flash("Saved “" + name + "” in " + state.dataFile + ".", "ok");
      return load();
    }).catch(fail);
  });

  /* ---------- containers & limits ---------- */

  var FIELDS = [
    ["insideL", "Inside length", "mm"], ["insideW", "Inside width", "mm"], ["insideH", "Inside height", "mm"],
    ["doorW", "Door width", "mm"], ["doorH", "Door height", "mm"], ["tareG", "Tare", "kg"], ["maxGrossG", "Maximum gross", "kg"]];

  function drawSettings() {
    var s = state.settings, box = byId("container-cards"); clear(box);
    s.containers.forEach(function (c) {
      var card = el("div", "ccard");
      var head = el("div", "head");
      head.appendChild(el("h3", "", c.label));
      head.appendChild(el("span", "chip " + (c.confirmed ? "ok" : "weight"), c.confirmed ? "confirmed by you " + c.confirmedAt : "typical — not confirmed"));
      var sp = el("span", "sp"); head.appendChild(sp);
      var en = el("label", "enable"); var cb = el("input"); cb.type = "checkbox"; cb.id = "c-" + c.code + "-enabled"; cb.checked = c.enabled;
      en.appendChild(cb); en.appendChild(document.createTextNode("Use in plans"));
      head.appendChild(en);
      card.appendChild(head);
      var grid = el("div", "grid4");
      FIELDS.forEach(function (f) {
        var fig = c[f[0]], id = "c-" + c.code + "-" + f[0];
        var fld = el("div", "field");
        var lab = el("label", "", f[1] + " "); lab.htmlFor = id; lab.appendChild(el("span", "hint", f[2]));
        var inp = el("input"); inp.type = "text"; inp.id = id; inp.inputMode = "decimal"; inp.autocomplete = "off";
        inp.value = f[2] === "kg" ? plainKg(fig.value) : String(fig.value);
        inp.setAttribute("data-figure", c.code);
        fld.appendChild(lab); fld.appendChild(inp);
        fld.appendChild(el("span", "src", "Source: " + fig.source));
        grid.appendChild(fld);
      });
      var other = el("div", "field"), ol = el("label", "", "Your own gross limit "); ol.htmlFor = "c-" + c.code + "-otherLimitKg";
      ol.appendChild(el("span", "hint", "kg, road / carrier / port"));
      var oi = el("input"); oi.type = "text"; oi.id = "c-" + c.code + "-otherLimitKg"; oi.inputMode = "decimal"; oi.autocomplete = "off";
      oi.value = c.otherLimitG ? plainKg(c.otherLimitG) : ""; oi.placeholder = "none set"; oi.setAttribute("data-figure", c.code);
      other.appendChild(ol); other.appendChild(oi);
      other.appendChild(el("span", "src", "The container rating is not a road limit. Set the lower of your truck, route, carrier and port limits."));
      grid.appendChild(other);
      var fr = el("div", "field"), frl = el("label", "", "Freight quote "); frl.htmlFor = "c-" + c.code + "-freight";
      frl.appendChild(el("span", "hint", "per container, " + s.currency));
      var fi = el("input"); fi.type = "text"; fi.id = "c-" + c.code + "-freight"; fi.inputMode = "decimal"; fi.autocomplete = "off";
      fi.value = plainMoney(c.freight); fi.placeholder = "optional";
      fr.appendChild(frl); fr.appendChild(fi);
      grid.appendChild(fr);
      card.appendChild(grid);
      var conf = el("label", "confirm"); var ci = el("input"); ci.type = "checkbox"; ci.id = "c-" + c.code + "-confirm"; ci.checked = c.confirmed;
      conf.appendChild(ci);
      conf.appendChild(document.createTextNode("Confirmed: I have checked these figures against the container I am booking — its CSC plate and door markings, or the carrier's specification for that container."));
      card.appendChild(conf);
      box.appendChild(card);
    });
    byId("allowL").value = s.allowance.l; byId("allowW").value = s.allowance.w; byId("allowH").value = s.allowance.h;
    byId("marginKg").value = s.marginG ? plainKg(s.marginG) : "";
    byId("currency").value = s.currency;
  }

  // Editing a figure takes the confirm tick off: it was given for the old numbers.
  byId("container-cards").addEventListener("input", function (ev) {
    var code = ev.target.getAttribute && ev.target.getAttribute("data-figure");
    if (code) { var c = byId("c-" + code + "-confirm"); if (c) c.checked = false; }
  });

  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    clearErrors(byId("settings-form"));
    var raw = { containers: [], allowL: byId("allowL").value, allowW: byId("allowW").value, allowH: byId("allowH").value,
      marginKg: byId("marginKg").value, currency: byId("currency").value };
    state.settings.containers.forEach(function (c) {
      var v = function (f) { return byId("c-" + c.code + "-" + f).value; };
      raw.containers.push({ code: c.code, enabled: byId("c-" + c.code + "-enabled").checked, insideL: v("insideL"), insideW: v("insideW"), insideH: v("insideH"),
        doorW: v("doorW"), doorH: v("doorH"), tareKg: v("tareG"), maxGrossKg: v("maxGrossG"), otherLimitKg: v("otherLimitKg"),
        freight: v("freight"), confirm: byId("c-" + c.code + "-confirm").checked });
    });
    api("PUT", "/api/settings", raw).then(function (st) {
      var before = state.settings.containers;
      state = st;
      drawSettings();
      var reset = st.settings.containers.filter(function (c, i) { return before[i] && before[i].confirmed && !c.confirmed; });
      flash("Saved." + (reset.length ? " " + reset.map(function (c) { return c.label; }).join(", ") + ": figures changed, so the confirmation was taken off — check them and confirm again." : "") +
        (last ? " Work the plan out again to use the new figures." : ""), reset.length ? "bad" : "ok");
      if (last) markStale();
    }).catch(function (err) {
      if (err.payload && err.payload.fieldErrors) {
        markErrors(err.payload.fieldErrors, function (f) {
          var map = { tareKg: "tareG", maxGrossKg: "maxGrossG" };
          var parts = f.split(".");
          if (parts.length === 2) return "c-" + parts[0] + "-" + (map[parts[1]] || parts[1]);
          return f;
        });
        flash("Nothing was saved: fix the figures marked.", "bad");
        return;
      }
      fail(err);
    });
  });

  /* ---------- saved jobs ---------- */

  function drawJobs() {
    var box = byId("jobs"); clear(box);
    if (!state.jobs.length) { box.appendChild(el("p", "empty", "No saved jobs yet. Work out a plan, then save it from the load plan.")); return; }
    state.jobs.forEach(function (j) {
      var r = el("div", "jobrow");
      r.appendChild(el("span", "name", j.name));
      var u = j.raw.cartonUnit || "mm";
      r.appendChild(el("span", "when", j.raw.cartonL + "×" + j.raw.cartonW + "×" + j.raw.cartonH + " " + u + " · " + j.raw.orderUnits + " units · saved " + j.savedAt));
      var open = el("button", "", "Open"); open.type = "button"; open.setAttribute("aria-label", "Open " + j.name);
      open.addEventListener("click", function () {
        fillRaw(j.raw); byId("jobName").value = j.name;
        plan({ raw: readRaw(), counts: j.counts || {} }, "load").then(function () { editingJob = j.id; });
      });
      var del = el("button", "danger", "Delete"); del.type = "button"; del.setAttribute("aria-label", "Delete " + j.name);
      del.addEventListener("click", function () {
        if (!window.confirm("Delete the saved job “" + j.name + "”? This cannot be undone.")) return;
        api("DELETE", "/api/jobs?id=" + encodeURIComponent(j.id)).then(function () { flash("Deleted “" + j.name + "”.", "ok"); return load(); }).catch(fail);
      });
      r.appendChild(open); r.appendChild(del);
      box.appendChild(r);
    });
  }

  /* ---------- start ---------- */

  function load() {
    return api("GET", "/api/state").then(function (st) {
      state = st;
      byId("data-file").textContent = st.dataFile;
      var sel = byId("palletPreset");
      if (sel.options.length === 1) {
        st.pallets.forEach(function (p) { var o = el("option", "", p.label); o.value = p.code; sel.appendChild(o); });
      }
      drawSettings();
      drawJobs();
      show(currentTab());
    });
  }
  load().catch(fail);
})();
