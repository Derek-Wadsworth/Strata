/**
 * Signed-out landing page. Matches the product sign-in mock (light split layout).
 * Sign in / Create account talk to the local Strata host today; Google and password
 * reset are UI placeholders until a provider like Cognito is wired.
 */
import { GetHostAccount } from "../wailsjs/go/main/App.js";

const $ = (id) => document.getElementById(id);

const state = {
  mode: "signin", // signin | register
  onSignedIn: null,
  toast: () => {},
};

export function initAuthLanding({ onSignedIn, toast }) {
  state.onSignedIn = onSignedIn;
  state.toast = toast || (() => {});

  $("auth-mode-signin").addEventListener("click", () => setMode("signin"));
  $("auth-mode-register").addEventListener("click", () => setMode("register"));
  $("auth-show-pass").addEventListener("click", toggleShowPassword);
  $("auth-forgot").addEventListener("click", () => {
    state.toast("Password reset will arrive with hosted accounts (e.g. Cognito).");
  });
  $("auth-google").addEventListener("click", () => {
    state.toast("Google sign-in will arrive with hosted accounts (e.g. Cognito).");
  });
  $("auth-form").addEventListener("submit", onSubmit);

  // Focus email like the mock.
  queueMicrotask(() => $("auth-email")?.focus());
}

export async function gateOnAuth() {
  const gate = $("auth-gate");
  const shell = $("app");
  try {
    const acct = await GetHostAccount();
    if (acct?.signedIn) {
      gate.classList.add("hidden");
      shell.classList.remove("hidden");
      document.documentElement.removeAttribute("data-auth");
      return true;
    }
  } catch {
    // treat as signed out
  }
  showGate();
  return false;
}

export function showGate() {
  $("auth-gate").classList.remove("hidden");
  $("app").classList.add("hidden");
  document.documentElement.setAttribute("data-auth", "landing");
  document.documentElement.setAttribute("data-theme", "light");
  setMode(state.mode);
  queueMicrotask(() => $("auth-email")?.focus());
}

function setMode(mode) {
  state.mode = mode;
  const signin = mode === "signin";
  $("auth-mode-signin").classList.toggle("active", signin);
  $("auth-mode-register").classList.toggle("active", !signin);
  $("auth-mode-signin").setAttribute("aria-selected", String(signin));
  $("auth-mode-register").setAttribute("aria-selected", String(!signin));
  $("auth-title").textContent = signin ? "Welcome back" : "Create your account";
  $("auth-lead").textContent = signin
    ? "Sign in to your Strata account."
    : "Create an account on your Strata host.";
  $("auth-submit").textContent = signin ? "Sign in" : "Create account";
  $("auth-password").autocomplete = signin ? "current-password" : "new-password";
  clearError();
}

function toggleShowPassword() {
  const input = $("auth-password");
  const btn = $("auth-show-pass");
  const show = input.type === "password";
  input.type = show ? "text" : "password";
  btn.textContent = show ? "Hide" : "Show";
}

function clearError() {
  const el = $("auth-error");
  el.textContent = "";
  el.classList.add("hidden");
}

function showError(msg) {
  const el = $("auth-error");
  el.textContent = msg;
  el.classList.remove("hidden");
}

async function enterWithoutAuth() {
  clearError();
  $("auth-gate").classList.add("hidden");
  $("app").classList.remove("hidden");
  document.documentElement.removeAttribute("data-auth");
  if (state.onSignedIn) await state.onSignedIn();
}

async function onSubmit(e) {
  e.preventDefault();
  // Auth is disconnected for now: Sign in / Create account just open the app.
  const submit = $("auth-submit");
  submit.disabled = true;
  try {
    await enterWithoutAuth();
  } finally {
    submit.disabled = false;
  }
}
