"use strict";

// Light or dark. This runs in the head, so the page never shows in the wrong
// one first. It follows the computer until the button picks the other, and
// follows it again once the button goes back.
const systemDark = matchMedia("(prefers-color-scheme: dark)");

function showTheme() {
  const system = systemDark.matches ? "dark" : "light";
  document.documentElement.dataset.theme = localStorage.getItem("theme") || system;
}

function switchTheme() {
  const system = systemDark.matches ? "dark" : "light";
  const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  if (next === system) localStorage.removeItem("theme");
  else localStorage.setItem("theme", next);
  showTheme();
}

systemDark.addEventListener("change", showTheme);
addEventListener("storage", showTheme); // switched in another window
showTheme();
