/* Selo shared UI helpers (progressive enhancement, no dependencies):
 *   1. mobile nav toggle — injects a menu button into .site-header on ≤960px
 *   2. roving keyboard navigation for [role="tablist"] / [role="tab"] groups
 *      (Arrow keys, Home, End) — skips lists that already handled the key.
 */
(function () {
  "use strict";

  /* ---------- Mobile nav ---------- */
  function initMobileNav() {
    var header = document.querySelector(".site-header");
    if (!header) return;
    var wrap = header.querySelector(".wrap");
    var nav = header.querySelector(".nav-links");
    var actions = header.querySelector(".nav-actions");
    if (!wrap || !nav) return;

    var btn = document.createElement("button");
    btn.type = "button";
    btn.className = "nav-toggle";
    btn.setAttribute("aria-label", "Open navigation menu");
    btn.setAttribute("aria-expanded", "false");
    btn.setAttribute("aria-controls", "primary-nav");
    var bars = document.createElement("span");
    bars.className = "nav-toggle-bars";
    bars.setAttribute("aria-hidden", "true");
    btn.appendChild(bars);

    nav.id = "primary-nav";
    if (actions && actions.parentNode === wrap) wrap.insertBefore(btn, actions);
    else wrap.appendChild(btn);

    function setOpen(open) {
      header.classList.toggle("nav-open", open);
      btn.setAttribute("aria-expanded", open ? "true" : "false");
      btn.setAttribute("aria-label", open ? "Close navigation menu" : "Open navigation menu");
    }
    btn.addEventListener("click", function () {
      setOpen(!header.classList.contains("nav-open"));
    });
    nav.addEventListener("click", function (e) {
      if (e.target && e.target.closest && e.target.closest("a")) setOpen(false);
    });
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && header.classList.contains("nav-open")) {
        setOpen(false);
        btn.focus();
      }
    });
    window.addEventListener("resize", function () {
      if (window.innerWidth > 960) setOpen(false);
    });
  }

  /* ---------- Tablist keyboard navigation ---------- */
  function initTablists() {
    document.addEventListener("keydown", function (e) {
      if (e.defaultPrevented) return;
      var tab = e.target && e.target.closest ? e.target.closest('[role="tab"]') : null;
      if (!tab) return;
      var list = tab.closest('[role="tablist"]');
      if (!list) return;
      var tabs = Array.prototype.slice.call(list.querySelectorAll('[role="tab"]'));
      var i = tabs.indexOf(tab);
      if (i < 0) return;
      var next = -1;
      if (e.key === "ArrowRight" || e.key === "ArrowDown") next = (i + 1) % tabs.length;
      else if (e.key === "ArrowLeft" || e.key === "ArrowUp") next = (i - 1 + tabs.length) % tabs.length;
      else if (e.key === "Home") next = 0;
      else if (e.key === "End") next = tabs.length - 1;
      if (next < 0) return;
      e.preventDefault();
      tabs[next].focus();
      tabs[next].click();
    });
  }

  function boot() {
    initMobileNav();
    initTablists();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot);
  else boot();
})();
