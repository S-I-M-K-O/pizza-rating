"use strict";

const API = "/api";
const MAX_SCORE = 6;
const TOP_COUNT = 5;
const REVIEWER_KEY = "pizza-rating:reviewer";
const SESSION_KEY = "pizza-rating:session";
const THEME_KEY = "pizza-rating:theme";

/* ---------- themes: everything that changes besides CSS lives here ---------- */

const THEMES = {
    pizzabox: {
        themeColor: "#d9b88c",
        icon: "icon-slice",
        romanRanks: false,
        copy: {
            stamp1: "Fresh", stamp2: "&", stamp3: "Hot",
            boardTitle: "Leaderboard",
            rateTitle: "Rate a pizzeria",
            submit: "Add rating",
            update: "Update rating",
            submitting: "Saving…",
            commentPlaceholder: "Crust, sauce, toppings, price…",
            showTop: "Show top 5 only",
            scoreHint: "6 is best",
        },
        scoreWords: { 1: "Never again", 2: "Bad", 3: "Okay", 4: "Good", 5: "Very good", 6: "Perfect" },
    },
    tavern: {
        themeColor: "#2b1d13",
        icon: "icon-d20",
        romanRanks: true,
        copy: {
            stamp1: "Roll", stamp2: "for", stamp3: "Pizza",
            boardTitle: "Hall of Legends",
            rateTitle: "Record your quest",
            submit: "Inscribe rating",
            update: "Amend the record",
            submitting: "Inscribing…",
            commentPlaceholder: "Tell the bards of crust, sauce and toppings…",
            showTop: "Show the top 5 only",
            scoreHint: "6 is legendary",
        },
        scoreWords: { 1: "Critical fail", 2: "Cursed", 3: "Mundane", 4: "Worthy", 5: "Enchanted", 6: "Legendary" },
    },
    neon: {
        themeColor: "#120d26",
        icon: "icon-slice",
        romanRanks: false,
        copy: {
            stamp1: "Open", stamp2: "till", stamp3: "late",
            boardTitle: "Tonight's top slices",
            rateTitle: "Drop a rating",
            submit: "Add rating",
            update: "Update rating",
            submitting: "Saving…",
            commentPlaceholder: "Crust, sauce, toppings, price…",
            showTop: "Show top 5 only",
            scoreHint: "6 is best",
        },
        scoreWords: { 1: "Never again", 2: "Bad", 3: "Okay", 4: "Good", 5: "Very good", 6: "Perfect" },
    },
};

let currentTheme = THEMES[document.documentElement.dataset.theme] ? document.documentElement.dataset.theme : "pizzabox";
const theme = () => THEMES[currentTheme];

const els = {
    list: document.getElementById("list"),
    summary: document.getElementById("summary"),
    names: document.getElementById("pizzeria-names"),
    form: document.getElementById("ratingForm"),
    pizzeria: document.getElementById("pizzeria"),
    reviewer: document.getElementById("reviewer"),
    pin: document.getElementById("pin"),
    pinRule: document.getElementById("pin-rule"),
    signIn: document.getElementById("sign-in"),
    signedIn: document.getElementById("signed-in"),
    signedInName: document.getElementById("signed-in-name"),
    signOut: document.getElementById("sign-out"),
    changePin: document.getElementById("change-pin"),
    pinLabel: document.querySelector('label[for="pin"]'),
    pinHint: document.getElementById("pin-hint"),
    newPinFields: document.getElementById("new-pin-fields"),
    newPinIntro: document.getElementById("new-pin-intro"),
    newPin: document.getElementById("new-pin"),
    newPinRepeat: document.getElementById("new-pin-repeat"),
    newPinActions: document.getElementById("new-pin-actions"),
    savePin: document.getElementById("save-pin"),
    cancelPin: document.getElementById("cancel-pin"),
    comment: document.getElementById("comment"),
    commentCount: document.getElementById("comment-count"),
    picker: document.getElementById("score-picker"),
    scoreWord: document.getElementById("score-word"),
    message: document.getElementById("message"),
    submit: document.querySelector('#ratingForm button[type="submit"]'),
    showMore: document.getElementById("show-more"),
    themeColor: document.querySelector('meta[name="theme-color"]'),
};

let openPizzerias = new Set();
let showAll = false;
let lastData = null;
let submitting = false;
let session = loadSession(); // { name, token } once signed in
let pinRule = { min: 4, max: 8 };
// null, "required" (still on the default PIN 0000) or "voluntary" (Change PIN)
let pinFlow = null;

/* ---------- session ---------- */

function loadSession() {
    try { return JSON.parse(localStorage.getItem(SESSION_KEY)); } catch { return null; }
}

function saveSession(value) {
    session = value;
    try {
        if (value) localStorage.setItem(SESSION_KEY, JSON.stringify(value));
        else localStorage.removeItem(SESSION_KEY);
    } catch { /* storage unavailable */ }
    renderAccount();
    if (lastData) {
        renderSummary(lastData);
        renderBoard(lastData);
    }
    updateSubmitLabel();
}

const isMe = (name) => !!session && name.toLowerCase() === session.name.toLowerCase();

/** fetch() with the session token; a 401 means the token is gone, so sign out locally. */
async function api(path, options = {}) {
    const headers = { Accept: "application/json", ...(options.headers || {}) };
    if (session) headers.Authorization = `Bearer ${session.token}`;
    const res = await fetch(`${API}${path}`, { ...options, headers });
    const body = res.status === 204 ? {} : await res.json().catch(() => ({}));
    if (res.status === 401 && session && path !== "/login") {
        saveSession(null);
        throw new Error("Your sign-in expired. Enter your name and PIN again.");
    }
    if (!res.ok) {
        const err = new Error(body.error || `Server responded with ${res.status}`);
        err.body = body;
        throw err;
    }
    return body;
}

function renderAccount() {
    const changing = pinFlow === "voluntary";
    els.signIn.hidden = !!session && !changing;
    els.signedIn.hidden = !session || changing;
    els.signedInName.textContent = session ? session.name : "";

    els.reviewer.readOnly = changing;
    els.newPinFields.hidden = !pinFlow;
    els.newPinActions.hidden = !changing;
    els.pinHint.hidden = !!pinFlow;
    els.pinLabel.firstChild.textContent = pinFlow ? "Current PIN " : "PIN ";
    els.newPinIntro.textContent = pinFlow === "required"
        ? "Your PIN is still the default 0000. Choose your own PIN: you'll use it from now on."
        : "Pick a new PIN. You'll be signed out on your other devices.";
}

function setPinFlow(flow) {
    pinFlow = flow;
    els.newPin.value = "";
    els.newPinRepeat.value = "";
    if (flow !== "required") els.pin.value = "";
    if (flow === "voluntary") els.reviewer.value = session.name;
    renderAccount();
}

/** Checks the two new-PIN fields; returns the new PIN or null (after showing why). */
function readNewPin() {
    const pin = els.newPin.value;
    if (!/^\d+$/.test(pin) || pin.length < pinRule.min || pin.length > pinRule.max) {
        fieldError(els.newPin, `Your new PIN must be ${pinRule.min} to ${pinRule.max} digits.`);
        return null;
    }
    if (pin === "0000") {
        fieldError(els.newPin, "0000 can't be your new PIN, pick another one.");
        return null;
    }
    if (pin !== els.newPinRepeat.value) {
        fieldError(els.newPinRepeat, "The two new PINs don't match.");
        return null;
    }
    return pin;
}

async function saveVoluntaryPin() {
    if (!/^\d+$/.test(els.pin.value)) return fieldError(els.pin, "Enter your current PIN.");
    const newPin = readNewPin();
    if (!newPin) return;
    els.savePin.disabled = true;
    try {
        const login = await api("/login", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ name: session.name, pin: els.pin.value, newPin }),
        });
        setPinFlow(null);
        saveSession({ name: login.name, token: login.token });
        showMessage("PIN changed. You're signed out on your other devices.", "success");
    } catch (err) {
        showMessage(`PIN not changed: ${err.message}`, "error");
    } finally {
        els.savePin.disabled = false;
    }
}

async function signOut() {
    try { await api("/logout", { method: "POST" }); } catch { /* signing out locally is enough */ }
    setPinFlow(null);
    saveSession(null);
    showMessage("Signed out.", "success");
    els.reviewer.focus();
}

/* ---------- small DOM helper: all user content goes through textContent ---------- */

function h(tag, props = {}, ...children) {
    const el = document.createElement(tag);
    for (const [key, value] of Object.entries(props)) {
        if (key === "class") el.className = value;
        else if (key === "text") el.textContent = value;
        else if (key.startsWith("on")) el.addEventListener(key.slice(2), value);
        else el.setAttribute(key, value);
    }
    for (const child of children) {
        if (child == null) continue;
        el.append(child instanceof Node ? child : document.createTextNode(String(child)));
    }
    return el;
}

function scoreIcon() {
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 28");
    svg.setAttribute("aria-hidden", "true");
    const use = document.createElementNS("http://www.w3.org/2000/svg", "use");
    use.setAttribute("href", `#${theme().icon}`);
    use.dataset.scoreIcon = "";
    svg.append(use);
    return svg;
}

/** Six icons, filled proportionally to the score. */
function scoreMeter(score) {
    const row = () => h("span", { class: "meter-row" }, ...Array.from({ length: MAX_SCORE }, scoreIcon));
    const fill = row();
    fill.classList.add("meter-fill");
    const meter = h("span", { class: "meter", role: "img", "aria-label": `${formatScore(score)} out of ${MAX_SCORE}` }, row(), fill);
    meter.style.setProperty("--fill", `${(score / MAX_SCORE) * 100}%`);
    return meter;
}

function formatScore(n) {
    return Number.isInteger(n) ? String(n) : n.toFixed(1);
}

function plural(n, word) {
    return `${n} ${word}${n === 1 ? "" : "s"}`;
}

function toRoman(n) {
    const map = [[10, "X"], [9, "IX"], [5, "V"], [4, "IV"], [1, "I"]];
    if (n >= 40) return String(n);
    let out = "";
    for (const [value, numeral] of map) {
        while (n >= value) { out += numeral; n -= value; }
    }
    return out;
}

/* ---------- leaderboard ---------- */

function rankPizzerias(data) {
    const sorted = [...data].sort(
        (a, b) => b.average - a.average || b.ratings.length - a.ratings.length || a.name.localeCompare(b.name)
    );
    // Competition ranking: equal averages share a rank (1, 2, 3, 3, 5).
    let rank = 0;
    return sorted.map((p, i) => {
        if (i === 0 || p.average !== sorted[i - 1].average) rank = i + 1;
        return { ...p, rank };
    });
}

function renderPizzeria(p) {
    const ratings = [...p.ratings].sort((a, b) => b.score - a.score);

    const reviews = h("ul", { class: "reviews" },
        ...ratings.map(r => h("li", { class: "review" },
            h("div", { class: "review-head" },
                h("span", { class: "reviewer" }, r.reviewer, isMe(r.reviewer) ? h("span", { class: "you", text: " (you)" }) : null),
                h("span", { class: "review-score", text: `${r.score}/${MAX_SCORE}` })
            ),
            r.comment
                ? h("p", { class: "comment", text: r.comment })
                : h("p", { class: "comment empty", text: "No comment" }),
            isMe(r.reviewer)
                ? h("div", { class: "review-actions" },
                    h("button", { type: "button", class: "link-btn", text: "Delete my rating", onclick: () => deleteRating(p.name) }))
                : null
        ))
    );

    const mine = myRating(p);
    const rateBtn = h("button", {
        type: "button",
        class: "rate-this",
        text: mine ? "Change your rating" : `Rate ${p.name}`,
        onclick: () => prefill(p.name),
    });

    const details = h("details", { class: "entry-details" },
        h("summary", { text: plural(ratings.length, "rating") }),
        reviews,
        rateBtn
    );
    if (openPizzerias.has(p.name)) details.open = true;
    details.addEventListener("toggle", () => {
        details.open ? openPizzerias.add(p.name) : openPizzerias.delete(p.name);
    });

    const rankText = theme().romanRanks ? toRoman(p.rank) : String(p.rank);
    const todo = session && !mine
        ? h("button", { type: "button", class: "todo", text: "Not rated by you yet", onclick: () => prefill(p.name) })
        : null;

    return h("li", { class: `entry${p.rank === 1 ? " is-top" : ""}` },
        h("span", { class: "rank", "aria-label": `Rank ${p.rank}`, text: rankText }),
        h("div", { class: "entry-main" },
            h("div", { class: "entry-head" },
                h("h3", { class: "entry-name", text: p.name }),
                h("span", { class: "entry-score" },
                    scoreMeter(p.average),
                    h("strong", { class: "avg", text: formatScore(p.average) })
                )
            ),
            todo,
            details
        )
    );
}

function myRating(p) {
    return session ? p.ratings.find(r => isMe(r.reviewer)) : undefined;
}

function findPizzeria(name) {
    const key = name.trim().replace(/\s+/g, " ").toLowerCase();
    return lastData?.find(p => p.name.toLowerCase() === key);
}

async function deleteRating(name) {
    if (!confirm(`Delete your rating for ${name}?`)) return;
    try {
        await api(`/rating?pizzeria=${encodeURIComponent(name)}`, { method: "DELETE" });
        showMessage(`Your rating for ${name} was deleted.`, "success");
        await loadPizzerias();
    } catch (err) {
        showMessage(`Rating not deleted: ${err.message}`, "error");
    }
}

function renderSummary(data) {
    const total = data.reduce((n, p) => n + p.ratings.length, 0);
    if (!data.length) {
        els.summary.textContent = "Our pizzeria leaderboard, scored 1 to 6.";
        return;
    }
    let text = `${plural(data.length, "pizzeria")} and ${plural(total, "rating")} so far.`;
    if (session) {
        const mine = data.filter(p => myRating(p)).length;
        text += mine === data.length
            ? ` You've rated all of them, ${session.name}.`
            : ` You've rated ${mine} of them, ${session.name}.`;
    } else {
        text += " Scored 1 to 6.";
    }
    els.summary.textContent = text;
}

function renderNames(data) {
    els.names.replaceChildren(...data.map(p => h("option", { value: p.name })));
}

function renderBoard(data) {
    if (data.length === 0) {
        els.showMore.hidden = true;
        els.list.replaceChildren(h("li", { class: "placeholder" },
            h("strong", { text: "No ratings yet." }), " Rate the last pizza you had."));
        return;
    }
    const ranked = rankPizzerias(data);
    els.list.replaceChildren(...ranked.map(p => {
        const item = renderPizzeria(p);
        // Ties on the cut-off rank stay visible, so "top 5" never splits a shared place.
        if (p.rank > TOP_COUNT) item.classList.add("is-extra");
        return item;
    }));
    updateShowMore(ranked.filter(p => p.rank > TOP_COUNT).length);
}

async function loadPizzerias() {
    els.list.setAttribute("aria-busy", "true");
    try {
        const data = await api("/pizzerias");
        lastData = data;

        renderSummary(data);
        renderNames(data);
        renderBoard(data);
        updateSubmitLabel();
    } catch (err) {
        els.showMore.hidden = true;
        console.error("Loading ratings failed:", err);
        els.list.replaceChildren(h("li", { class: "placeholder is-error" },
            "Couldn't load ratings. Check that the backend is running, then ",
            h("button", { type: "button", class: "link-btn", text: "try again", onclick: loadPizzerias }),
            "."
        ));
    } finally {
        els.list.setAttribute("aria-busy", "false");
    }
}

function updateShowMore(extraCount) {
    els.showMore.hidden = extraCount === 0;
    els.list.classList.toggle("is-collapsed", !showAll);
    els.showMore.setAttribute("aria-expanded", String(showAll));
    els.showMore.textContent = showAll
        ? theme().copy.showTop
        : `Show ${extraCount} more ${extraCount === 1 ? "pizzeria" : "pizzerias"}`;
    els.showMore.dataset.extra = extraCount;
}

function toggleShowAll() {
    showAll = !showAll;
    updateShowMore(Number(els.showMore.dataset.extra));
    if (showAll) {
        els.list.querySelector(".is-extra summary")?.focus({ preventScroll: true });
    }
}

/* ---------- theme switching ---------- */

function applyTheme(name, { animate = false } = {}) {
    if (!THEMES[name]) name = "pizzabox";
    currentTheme = name;
    const t = theme();

    document.documentElement.dataset.theme = name;
    els.themeColor.setAttribute("content", t.themeColor);
    document.getElementById(`theme-${name}`).checked = true;

    document.querySelectorAll("[data-copy]").forEach(el => {
        const text = t.copy[el.dataset.copy];
        if (text != null && el !== els.submit) el.textContent = text;
    });
    updateSubmitLabel();
    document.querySelectorAll("[data-copy-placeholder]").forEach(el => {
        el.placeholder = t.copy[el.dataset.copyPlaceholder];
    });
    document.querySelectorAll("use[data-score-icon]").forEach(u => u.setAttribute("href", `#${t.icon}`));
    els.picker.querySelectorAll(".score-option").forEach((label, i) => {
        const word = t.scoreWords[i + 1];
        label.title = word;
        label.querySelector(".visually-hidden").textContent = word;
    });
    updateScoreWord();
    if (lastData) renderBoard(lastData); // re-render for theme-specific rank numerals

    if (animate) {
        // One deliberate moment per switch (the neon title "powers on"); CSS skips it for reduced motion.
        document.documentElement.classList.remove("theme-enter");
        void document.documentElement.offsetWidth;
        document.documentElement.classList.add("theme-enter");
    }
}

function onThemeChange(e) {
    try { localStorage.setItem(THEME_KEY, e.target.value); } catch { /* storage unavailable */ }
    applyTheme(e.target.value, { animate: true });
}

/* ---------- form ---------- */

function buildScorePicker() {
    for (let i = 1; i <= MAX_SCORE; i++) {
        const id = `score-${i}`;
        const input = h("input", { type: "radio", name: "score", id, value: String(i), class: "visually-hidden" });
        input.addEventListener("change", updateScoreWord);
        const label = h("label", { for: id, class: "score-option", title: theme().scoreWords[i] },
            scoreIcon(),
            h("span", { class: "score-num", text: i }),
            h("span", { class: "visually-hidden", text: theme().scoreWords[i] })
        );
        els.picker.append(input, label);
    }
}

function selectedScore() {
    const checked = els.form.querySelector('input[name="score"]:checked');
    return checked ? Number(checked.value) : null;
}

function updateScoreWord() {
    const score = selectedScore();
    els.picker.querySelectorAll(".score-option").forEach((label, i) => {
        label.classList.toggle("is-on", score != null && i < score);
    });
    els.scoreWord.textContent = score ? `${score}: ${theme().scoreWords[score]}` : theme().copy.scoreHint;
}

/** "Add rating" or "Update rating", depending on whether you already rated the typed pizzeria. */
function updateSubmitLabel() {
    if (submitting) return;
    const p = findPizzeria(els.pizzeria.value);
    els.submit.textContent = p && myRating(p) ? theme().copy.update : theme().copy.submit;
}

function setScore(score) {
    els.form.querySelectorAll('input[name="score"]').forEach(r => { r.checked = Number(r.value) === score; });
    updateScoreWord();
}

function prefill(name) {
    els.pizzeria.value = name;
    const mine = myRating(findPizzeria(name) || { ratings: [] });
    if (mine) {
        setScore(mine.score);
        els.comment.value = mine.comment;
        updateCounter();
    }
    updateSubmitLabel();
    document.getElementById("rate").scrollIntoView({ behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth", block: "start" });
    const next = session ? els.form.querySelector('input[name="score"]') : (els.reviewer.value ? els.pin : els.reviewer);
    next.focus({ preventScroll: true });
}

function showMessage(text, type) {
    els.message.textContent = text;
    els.message.className = `message is-${type}`;
    els.message.hidden = false;
    clearTimeout(showMessage.timer);
    if (type === "success") {
        showMessage.timer = setTimeout(() => { els.message.hidden = true; }, 5000);
    }
}

function fieldError(input, text) {
    showMessage(text, "error");
    input.focus();
    return false;
}

function validate() {
    if (!els.pizzeria.value.trim()) return fieldError(els.pizzeria, "Enter the pizzeria's name.");
    if (!session) {
        if (!els.reviewer.value.trim()) return fieldError(els.reviewer, "Enter your name.");
        const pin = els.pin.value;
        if (!/^\d+$/.test(pin) || pin.length < pinRule.min || pin.length > pinRule.max) {
            return fieldError(els.pin, `Enter a PIN of ${pinRule.min} to ${pinRule.max} digits.`);
        }
        if (pinFlow === "required" && !readNewPin()) return false;
    }
    if (!selectedScore()) return fieldError(els.form.querySelector('input[name="score"]'), "Pick a score from 1 to 6.");
    return true;
}

async function onSubmit(e) {
    e.preventDefault();
    if (pinFlow === "voluntary") return saveVoluntaryPin(); // Enter inside the Change PIN fields
    if (!validate()) return;

    const payload = {
        pizzeria: els.pizzeria.value.trim(),
        score: selectedScore(),
        comment: els.comment.value.trim(),
    };

    let changedPin = false;
    submitting = true;
    els.submit.disabled = true;
    els.submit.textContent = theme().copy.submitting;
    try {
        // Not signed in yet: the first rating signs you in (or claims your name).
        if (!session) {
            const credentials = { name: els.reviewer.value.trim(), pin: els.pin.value };
            if (pinFlow === "required") credentials.newPin = els.newPin.value;
            let login;
            try {
                login = await api("/login", {
                    method: "POST",
                    headers: { "Content-Type": "application/json" },
                    body: JSON.stringify(credentials),
                });
            } catch (err) {
                if (err.body?.pinChangeRequired) {
                    // Existing player on the default PIN: ask for a new one, then they submit again.
                    setPinFlow("required");
                    showMessage(err.message, "info");
                    els.newPin.focus();
                    return;
                }
                throw err;
            }
            try { localStorage.setItem(REVIEWER_KEY, login.name); } catch { /* storage unavailable */ }
            changedPin = pinFlow === "required";
            setPinFlow(null);
            saveSession({ name: login.name, token: login.token });
        }

        const result = await api("/rating", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(payload),
        });
        const verb = result.status === "rating updated" ? "updated" : "added";
        showMessage(`${changedPin ? "New PIN saved. " : ""}Rating ${verb} for ${payload.pizzeria}.`, "success");

        els.pizzeria.value = "";
        els.comment.value = "";
        els.form.querySelectorAll('input[name="score"]').forEach(r => { r.checked = false; });
        updateScoreWord();
        updateCounter();
        await loadPizzerias();
    } catch (err) {
        console.error("Saving rating failed:", err);
        showMessage(`Rating not saved: ${err.message}`, "error");
    } finally {
        submitting = false;
        els.submit.disabled = false;
        updateSubmitLabel();
    }
}

function updateCounter() {
    els.commentCount.textContent = `${els.comment.value.length} / ${els.comment.maxLength}`;
}

async function loadSettings() {
    try {
        const settings = await api("/settings");
        pinRule = { min: settings.pinMinLength, max: settings.pinMaxLength };
        els.pin.minLength = pinRule.min;
        els.pin.maxLength = pinRule.max;
        els.pinRule.textContent = `(${pinRule.min}–${pinRule.max} digits)`;
    } catch { /* keep the defaults */ }
}

async function checkSession() {
    if (!session) return;
    try {
        const me = await api("/me");
        if (me.name !== session.name) saveSession({ ...session, name: me.name });
    } catch { /* api() already signed out on 401; keep the session on network errors */ }
}

function init() {
    buildScorePicker();
    renderAccount();
    try {
        const saved = localStorage.getItem(REVIEWER_KEY);
        if (saved) els.reviewer.value = saved;
    } catch { /* storage unavailable */ }

    document.querySelectorAll('input[name="theme"]').forEach(r => r.addEventListener("change", onThemeChange));
    applyTheme(currentTheme);

    els.form.addEventListener("submit", onSubmit);
    els.pizzeria.addEventListener("input", updateSubmitLabel);
    els.signOut.addEventListener("click", signOut);
    els.changePin.addEventListener("click", () => { setPinFlow("voluntary"); els.pin.focus(); });
    els.cancelPin.addEventListener("click", () => { setPinFlow(null); els.message.hidden = true; });
    els.savePin.addEventListener("click", saveVoluntaryPin);
    // Typing another name after "PIN still 0000" starts over with a normal sign-in.
    els.reviewer.addEventListener("input", () => { if (pinFlow === "required") setPinFlow(null); });
    els.comment.addEventListener("input", updateCounter);
    els.showMore.addEventListener("click", toggleShowAll);
    loadSettings();
    checkSession().then(loadPizzerias);
}

init();
