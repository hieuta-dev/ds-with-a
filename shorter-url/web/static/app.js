"use strict";

(() => {
  const TIMEOUT_MS = 15000;
  const MAX_URL_LENGTH = 2048;

  const NETWORK_MESSAGE = "We couldn't reach the server. Check your connection and try again.";
  const GENERIC_MESSAGE = "Something went wrong. Please try again.";
  const LONG_URL_MESSAGE =
    "Enter a full web address starting with http:// or https://. Spaces and special characters " +
    "must be percent-encoded, and links to this site can't be shortened.";
  const ALIAS_MESSAGE = "Use exactly 7 letters or numbers.";

  const byId = (id) => document.getElementById(id);
  const form = byId("create-form");
  const formError = byId("form-error");
  const submit = byId("submit");
  const result = byId("result");
  const shortURL = byId("short-url");
  const copy = byId("copy");
  const open = byId("open");
  const copyStatus = byId("copy-status");
  const status = byId("status");
  const longField = { input: byId("long-url"), error: byId("long-url-error") };
  const aliasField = { input: byId("custom-url"), error: byId("custom-url-error") };

  // Error codes from specs/contracts/openapi.yaml. An error without a field
  // is shown above the button.
  const ERRORS = new Map([
    ["invalid_long_url", { field: longField, text: LONG_URL_MESSAGE }],
    ["invalid_custom_url", { field: aliasField, text: ALIAS_MESSAGE }],
    ["alias_taken", { field: aliasField, text: "That alias is already taken. Try another." }],
    ["code_unavailable", { text: "We can't create links right now. Please try again in a moment." }],
    ["rate_limited", { text: "Too many links created. Please wait a few minutes and try again." }],
  ]);
  const GENERIC_ERROR = { text: GENERIC_MESSAGE };
  const NETWORK_ERROR = { text: NETWORK_MESSAGE };

  let sending = false;

  function setFieldError(field, text) {
    // Skip unchanged text, so that it is not announced on every keystroke.
    if (field.error.textContent !== text) {
      field.error.textContent = text;
    }
    if (text) {
      field.input.setAttribute("aria-invalid", "true");
    } else {
      field.input.removeAttribute("aria-invalid");
    }
  }

  function showError({ field, text }) {
    if (field) {
      setFieldError(field, text);
      field.input.focus();
    } else {
      formError.textContent = text;
    }
  }

  function isValidLongURL(value) {
    if (value.length > MAX_URL_LENGTH || !/^https?:\/\/[^/?#]/i.test(value) || !/^[!-~]+$/.test(value)) {
      return false;
    }
    try {
      return new URL(value).hostname !== location.hostname;
    } catch {
      return false;
    }
  }

  const isValidAlias = (value) => /^([0-9A-Za-z]{7})?$/.test(value);

  function checkAlias(finished) {
    const value = aliasField.input.value.trim();
    // While someone is still typing, a short alias is unfinished rather than wrong.
    const unfinished = !finished && aliasField.error.textContent !== ALIAS_MESSAGE && /^[0-9A-Za-z]{1,6}$/.test(value);
    const valid = isValidAlias(value) || unfinished;
    setFieldError(aliasField, valid ? "" : ALIAS_MESSAGE);
    return valid;
  }

  function setSending(value) {
    sending = value;
    submit.disabled = value;
    submit.textContent = value ? "Shortening…" : "Shorten";
    form.setAttribute("aria-busy", String(value));
  }

  // Resolves to {shortURL} or {error}; never rejects.
  async function createLink(body) {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), TIMEOUT_MS);
    let response;
    let text;
    try {
      response = await fetch("/urls", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
        signal: controller.signal,
      });
      text = await response.text();
    } catch {
      return { error: NETWORK_ERROR };
    } finally {
      clearTimeout(timer);
    }

    let data;
    try {
      data = JSON.parse(text);
    } catch {
      return { error: GENERIC_ERROR };
    }
    if (response.ok && typeof data?.shortURL === "string") {
      return { shortURL: data.shortURL };
    }
    return { error: ERRORS.get(data?.error?.code) ?? GENERIC_ERROR };
  }

  function showResult(url) {
    shortURL.textContent = url;
    open.href = url;
    result.hidden = false;
    status.textContent = `Your short link is ready: ${url}`;
  }

  function clearResult() {
    result.hidden = true;
    copyStatus.textContent = "";
    status.textContent = "";
  }

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (sending) {
      return;
    }
    formError.textContent = "";
    clearResult();

    const longURL = longField.input.value.trim();
    const customURL = aliasField.input.value.trim();
    const longValid = isValidLongURL(longURL);
    setFieldError(longField, longValid ? "" : LONG_URL_MESSAGE);
    const aliasValid = checkAlias(true);
    if (!longValid || !aliasValid) {
      (longValid ? aliasField : longField).input.focus();
      return;
    }

    const buttonHadFocus = document.activeElement === submit;
    setSending(true);
    status.textContent = "Creating your short link…";
    const outcome = await createLink(customURL ? { longURL, customURL } : { longURL });
    setSending(false);
    status.textContent = "";
    // Disabling the button can drop its focus. Give it back unless the user moved on.
    if (buttonHadFocus && (document.activeElement === document.body || !document.activeElement)) {
      submit.focus();
    }

    if (outcome.error) {
      showError(outcome.error);
    } else {
      showResult(outcome.shortURL);
    }
  });

  // A fast reply can enable the button again between the two clicks of a double
  // click, or while Enter is held down. Neither may create a second link.
  submit.addEventListener("click", (event) => {
    if (event.detail > 1) {
      event.preventDefault();
    }
  });
  form.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && event.repeat) {
      event.preventDefault();
    }
  });

  longField.input.addEventListener("input", () => setFieldError(longField, ""));
  aliasField.input.addEventListener("input", () => checkAlias(false));
  // "change" fires on leaving the field, but also just before Enter submits.
  aliasField.input.addEventListener("change", () => checkAlias(true));

  copy.addEventListener("click", async () => {
    copyStatus.textContent = "";
    try {
      await navigator.clipboard.writeText(shortURL.textContent);
      copyStatus.textContent = "Copied to your clipboard.";
    } catch {
      // Blocked, or the page is not on HTTPS or localhost.
      getSelection().selectAllChildren(shortURL);
      copyStatus.textContent = "Copying is blocked, so the link is selected. Copy it from there.";
    }
  });

  submit.disabled = false;
})();
