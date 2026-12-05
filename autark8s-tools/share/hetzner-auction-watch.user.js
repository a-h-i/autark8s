// ==UserScript==
// @name         Hetzner auction watch: press Order, keep Robot signed in
// @namespace    https://github.com/a-h-i/autark8s
// @version      1
// @description  The browser half of autark8s-hetzner-auction-watch: presses Order for the server it names, and tells it whether Robot is signed in.
// @match        https://www.hetzner.com/sb*
// @match        https://www.hetzner.com/de/sb*
// @match        https://robot.hetzner.com/*
// @match        https://accounts.hetzner.com/*
// @grant        GM_xmlhttpRequest
// @grant        GM_getValue
// @grant        GM_setValue
// @connect      127.0.0.1
// @run-at       document-idle
// ==/UserScript==

// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Install: add Tampermonkey to Chrome, open its dashboard, and paste this file
// as a new script. Keep a Robot tab open (pinned is easiest) and leave the
// watcher running. Nothing here ever confirms a purchase: Robot's confirmation
// page waits for your click.

(function () {
  "use strict";

  const WATCHER = "http://127.0.0.1:47615/"; // the watcher's SIGN_IN_PORT
  const KEEP_ALIVE_MINUTES = 5;

  // Tell the watcher "signed-in" or "signed-out". Nothing else leaves the page.
  function report(word) {
    GM_xmlhttpRequest({ method: "POST", url: WATCHER, data: word, headers: { "Content-Type": "text/plain" }, onerror() {} });
  }

  // The auction page, opened by the watcher with #auction-watch-order=<id>: send the
  // same POST as the page's own Order button, from hetzner.com so that Robot's
  // SameSite=Lax session cookie goes with it. Same fields as serverboerse.js:
  // the server, culture, an IPv4 address (ip[1266]) and the currency.
  if (location.hostname === "www.hetzner.com") {
    const match = location.hash.match(/^#auction-watch-order=(\d+)$/);
    if (!match) return;
    history.replaceState(null, "", location.pathname + location.search); // reloading must not order again
    const id = match[1];
    const pk = document.cookie
      .split(";")
      .map((c) => c.trim())
      .find((c) => c.startsWith("pk="));
    const form = document.createElement("form");
    form.method = "post";
    form.action = "https://robot.hetzner.com/order/marketConfirm" + (pk ? "?" + atob(pk.slice(3)) : "");
    const fields = [
      ["id", id],
      ["server_id", id],
      ["culture", "en_GB"],
      ["ip[1266]", "1"],
      ["currency", "EUR"],
    ];
    for (const [name, value] of fields) {
      form.appendChild(Object.assign(document.createElement("input"), { type: "hidden", name, value }));
    }
    document.body.appendChild(form);
    form.submit();
    return;
  }

  // Hetzner's sign-in. Robot sends you here when its session has ended; while
  // your Hetzner account is still signed in, it sends you straight back. So
  // only a page that is still here after 5 seconds, asking for a password or
  // on /login, means signed out.
  if (location.hostname === "accounts.hetzner.com") {
    setTimeout(() => {
      if (document.querySelector('input[type="password"]') || location.pathname.startsWith("/login")) report("signed-out");
    }, 5000);
    return;
  }

  // Robot. Its order pages open signed out too; every other page redirects to
  // the sign-in when signed out, so reaching one means signed in.
  if (location.pathname.startsWith("/order")) return;
  report("signed-in");

  // Reload every KEEP_ALIVE_MINUTES to keep the session alive: one tab at a
  // time, and never one you have typed in.
  let typed = false;
  document.addEventListener("input", () => (typed = true));
  setInterval(() => {
    if (typed || Date.now() - GM_getValue("lastReload", 0) < (KEEP_ALIVE_MINUTES - 0.5) * 60000) return;
    GM_setValue("lastReload", Date.now());
    location.reload();
  }, KEEP_ALIVE_MINUTES * 60000);
})();
