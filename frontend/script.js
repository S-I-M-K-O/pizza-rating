"use strict";

const API = "/api";
const MAX_SCORE = 6;
const TOP_COUNT = 5;
const DEFAULT_THEME = "tavern";
const REVIEWER_KEY = "pizza-rating:reviewer";
const SESSION_KEY = "pizza-rating:session";
const THEME_KEY = "pizza-rating:theme";
const PREFS_KEY = "pizza-rating:prefs";
const SKIP_LOGIN_KEY = "pizza-rating:skip-login"; // sessionStorage: "Just look around" for this tab
const CITY_KEY = "pizza-rating:city";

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
            loginTitle: "Who's hungry?",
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
            loginTitle: "Who goes there?",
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
            loginTitle: "Who's out tonight?",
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

let currentTheme = THEMES[document.documentElement.dataset.theme] ? document.documentElement.dataset.theme : DEFAULT_THEME;
const theme = () => THEMES[currentTheme];

const $ = (id) => document.getElementById(id);
const els = {
    list: $("list"),
    summary: $("summary"),
    names: $("pizzeria-names"),
    search: $("search"),
    filters: $("filters"),
    sort: $("sort"),
    form: $("ratingForm"),
    pizzeria: $("pizzeria"),
    signedIn: $("signed-in"),
    signedOut: $("signed-out"),
    signedInName: $("signed-in-name"),
    signOut: $("sign-out"),
    changePin: $("change-pin"),
    formSignIn: $("form-sign-in"),
    comment: $("comment"),
    commentCount: $("comment-count"),
    picker: $("score-picker"),
    scoreWord: $("score-word"),
    message: $("message"),
    submit: document.querySelector('#ratingForm button[type="submit"]'),
    showMore: $("show-more"),
    themeColor: document.querySelector('meta[name="theme-color"]'),
    // settings
    settings: $("settings"),
    settingsBtn: $("settings-btn"),
    prefShowAll: $("pref-show-all"),
    prefExpand: $("pref-expand"),
    settingsAccount: $("settings-account"),
    settingsAccountActions: $("settings-account-actions"),
    settingsChangePin: $("settings-change-pin"),
    settingsSignOut: $("settings-sign-out"),
    // login dialog
    login: $("login"),
    loginForm: $("login-form"),
    loginTitle: $("login-title"),
    loginIntro: $("login-intro"),
    loginMessage: $("login-message"),
    loginName: $("login-name"),
    loginPin: $("login-pin"),
    loginPinLabel: $("login-pin-label"),
    pinRule: $("pin-rule"),
    loginHint: $("login-hint"),
    loginNewPinFields: $("login-new-pin-fields"),
    loginNewPin: $("login-new-pin"),
    loginNewPinRepeat: $("login-new-pin-repeat"),
    loginSubmit: $("login-submit"),
    loginSkip: $("login-skip"),
    // details dialog
    details: $("details"),
    detailsForm: $("details-form"),
    detailsTitle: $("details-title"),
    detailsMessage: $("details-message"),
    dAddress: $("d-address"),
    dPrice: $("d-price"),
    dHours: $("d-hours"),
    dTags: $("d-tags"),
    photoInput: $("photo-input"),
    hero: $("hero"),
    // city
    cityBtn: $("city-btn"),
    cityName: $("city-name"),
    cityInput: $("city-input"),
    cityList: $("city-list"),
    cityChips: $("city-chips"),
    citySwitch: $("city-switch"),
    exportCity: $("export-city"),
    exportPizzerias: $("export-pizzerias"),
    exportRatings: $("export-ratings"),
    // admin dialog
    admin: $("admin"),
    adminForm: $("admin-form"),
    adminTitle: $("admin-title"),
    adminIntro: $("admin-intro"),
    adminMessage: $("admin-message"),
    adminRenameField: $("admin-rename-field"),
    adminNewName: $("admin-new-name"),
    adminMergeField: $("admin-merge-field"),
    adminMergeInto: $("admin-merge-into"),
    adminSubmit: $("admin-submit"),
};

/* ---------- state ---------- */

// Leaderboard preferences from the settings menu, remembered in this browser.
const prefs = { showAll: false, expandRatings: false, ...loadJSON(localStorage, PREFS_KEY, {}) };
// Pizzerias the user opened or closed by hand; everything else follows prefs.expandRatings.
const toggledPizzerias = new Map();
let showAll = prefs.showAll;
let filter = "all";
let lastData = null;
let submitting = false;
let session = loadJSON(localStorage, SESSION_KEY, null); // { name, token } once signed in
let wishlist = []; // normalized pizzeria names
let pinRule = { min: 4, max: 8 };
let loginMode = "signin"; // "signin" | "required" (still on 0000) | "change"
let afterLogin = null;    // what to do once signed in (e.g. finish the rating)
let pinChangeFor = "";    // the name that still has PIN 0000 (loginMode "required")
let editingPizzeria = null;
let photoTarget = null;
let isAdmin = false;
let city = (() => { try { return localStorage.getItem(CITY_KEY) || ""; } catch { return ""; } })(); // set from the server default if empty
let adminAction = null; // { kind: "rename" | "merge", name }
let editingReview = null; // pizzeria name whose own review is being edited inline

function loadJSON(storage, key, fallback) {
    try { return JSON.parse(storage.getItem(key)) ?? fallback; } catch { return fallback; }
}

function store(storage, key, value) {
    try {
        if (value == null) storage.removeItem(key);
        else storage.setItem(key, typeof value === "string" ? value : JSON.stringify(value));
    } catch { /* storage unavailable */ }
}

function lastReviewer() {
    try { return localStorage.getItem(REVIEWER_KEY) || ""; } catch { return ""; }
}

const norm = (name) => name.trim().replace(/\s+/g, " ").toLowerCase();
const pKey = (p) => `${norm(p.city || city)}|${norm(p.name)}`;
const cityQ = () => `city=${encodeURIComponent(city)}`;
const q = (pizzeria) => `pizzeria=${encodeURIComponent(pizzeria)}&${cityQ()}`;
const isMe = (name) => !!session && name.toLowerCase() === session.name.toLowerCase();
const reducedMotion = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

/* ---------- API ---------- */

/** fetch() with the session token; a 401 means the token is gone, so sign out locally. */
async function api(path, options = {}) {
    const headers = { Accept: "application/json", ...(options.headers || {}) };
    if (session) headers.Authorization = `Bearer ${session.token}`;
    const res = await fetch(`${API}${path}`, { ...options, headers });
    const body = res.status === 204 ? {} : await res.json().catch(() => ({}));
    if (res.status === 401 && session && path !== "/login") {
        saveSession(null);
        openLogin("signin");
        throw new Error("Your sign-in expired. Please sign in again.");
    }
    if (!res.ok) {
        const err = new Error(body.error || `Server responded with ${res.status}`);
        err.body = body;
        throw err;
    }
    return body;
}

const jsonBody = (data) => ({ headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });

/* ---------- session & account ---------- */

function saveSession(value) {
    session = value;
    store(localStorage, SESSION_KEY, value);
    if (!value) {
        wishlist = [];
        isAdmin = false;
    }
    renderAccount();
    refreshBoard();
    updateSubmitLabel();
}

function renderAccount() {
    els.signedIn.hidden = !session;
    els.signedOut.hidden = !!session;
    els.signedInName.textContent = session ? session.name : "";
    els.settingsAccount.textContent = session
        ? `Signed in as ${session.name}.`
        : "Not signed in.";
    els.settingsAccountActions.hidden = false;
    els.settingsChangePin.hidden = !session;
    els.settingsSignOut.textContent = session ? "Sign out" : "Sign in";
}

async function signOut() {
    try { await api("/logout", { method: "POST" }); } catch { /* signing out locally is enough */ }
    saveSession(null);
    showMessage("Signed out.", "success");
}

/** Runs fn now if signed in, otherwise after a successful sign-in. */
function requireSignIn(fn) {
    if (session) fn();
    else openLogin("signin", fn);
}

/* ---------- login dialog: sign in, forced PIN change (0000), Change PIN ---------- */

function openLogin(mode = "signin", then = null) {
    loginMode = mode;
    afterLogin = then;
    els.loginForm.reset();
    els.loginMessage.hidden = true;
    if (mode === "change") els.loginName.value = session.name;
    else els.loginName.value = lastReviewer();
    renderLogin();
    if (!els.login.open) els.login.showModal();
    (mode === "change" || els.loginName.value ? els.loginPin : els.loginName).focus();
}

function renderLogin() {
    const m = loginMode;
    els.loginTitle.textContent = m === "signin" ? theme().copy.loginTitle : m === "required" ? "Choose your own PIN" : "Change your PIN";
    els.loginIntro.textContent = {
        signin: "Sign in with your name and PIN to rate, add photos and keep a want-to-try list. New here? The PIN you pick now protects your name.",
        required: "Your PIN is still the default 0000. Choose your own PIN: you'll use it from now on, and 0000 stops working.",
        change: "Enter your current PIN and pick a new one. You'll be signed out on your other devices.",
    }[m];
    els.loginName.readOnly = m === "change";
    els.loginPinLabel.textContent = m === "signin" ? "PIN" : "Current PIN";
    els.loginHint.hidden = m !== "signin";
    els.loginNewPinFields.hidden = m === "signin";
    els.loginSubmit.textContent = { signin: "Sign in", required: "Save PIN & sign in", change: "Save new PIN" }[m];
    els.loginSkip.textContent = m === "signin" ? "Just look around" : "Cancel";
}

function loginError(input, text) {
    showIn(els.loginMessage, text, "error");
    input.focus();
    return null;
}

function validPin(pin) {
    return /^\d+$/.test(pin) && pin.length >= pinRule.min && pin.length <= pinRule.max;
}

async function onLoginSubmit(e) {
    e.preventDefault();
    const name = els.loginName.value.trim();
    const pin = els.loginPin.value;
    if (!name) return loginError(els.loginName, "Enter your name.");
    if (!validPin(pin)) return loginError(els.loginPin, `Enter a PIN of ${pinRule.min} to ${pinRule.max} digits.`);

    const body = { name, pin };
    if (loginMode !== "signin") {
        const newPin = els.loginNewPin.value;
        if (!validPin(newPin)) return loginError(els.loginNewPin, `Your new PIN must be ${pinRule.min} to ${pinRule.max} digits.`);
        if (newPin === "0000") return loginError(els.loginNewPin, "0000 can't be your new PIN, pick another one.");
        if (newPin !== els.loginNewPinRepeat.value) return loginError(els.loginNewPinRepeat, "The two new PINs don't match.");
        body.newPin = newPin;
    }

    els.loginSubmit.disabled = true;
    try {
        const res = await api("/login", { method: "POST", ...jsonBody(body) });
        const mode = loginMode;
        const next = afterLogin;
        afterLogin = null;
        store(localStorage, REVIEWER_KEY, res.name); // plain text, like older versions stored it
        store(sessionStorage, SKIP_LOGIN_KEY, null);
        els.login.close();
        saveSession({ name: res.name, token: res.token });
        await loadMe();
        refreshBoard();
        showMessage(
            mode === "change" ? "PIN changed. You're signed out on your other devices."
                : mode === "required" ? `New PIN saved. Welcome back, ${res.name}!`
                : res.created ? `Welcome, ${res.name}! The name is yours now.`
                : `Welcome back, ${res.name}!`,
            "success");
        if (next) next();
    } catch (err) {
        if (err.body?.pinChangeRequired) {
            loginMode = "required";
            pinChangeFor = norm(name);
            renderLogin();
            els.loginMessage.hidden = true; // the intro already explains what to do
            els.loginNewPin.focus();
        } else {
            showIn(els.loginMessage, err.message, "error");
        }
    } finally {
        els.loginSubmit.disabled = false;
    }
}

function skipLogin() {
    if (loginMode === "signin") store(sessionStorage, SKIP_LOGIN_KEY, "1");
    afterLogin = null;
    els.login.close();
}

async function loadMe() {
    if (!session) return;
    try {
        const me = await api("/me");
        wishlist = me.wishlist || [];
        isAdmin = !!me.isAdmin;
        if (me.name !== session.name) saveSession({ ...session, name: me.name });
    } catch { /* api() already handled 401; keep the session on network errors */ }
}

/* ---------- small DOM helpers: all user content goes through textContent ---------- */

function h(tag, props = {}, ...children) {
    const el = document.createElement(tag);
    for (const [key, value] of Object.entries(props)) {
        if (value == null || value === false) continue;
        if (key === "class") el.className = value;
        else if (key === "text") el.textContent = value;
        else if (key.startsWith("on")) el.addEventListener(key.slice(2), value);
        else el.setAttribute(key, value);
    }
    for (const child of children.flat()) {
        if (child == null || child === false) continue;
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

const formatScore = (n) => (Number.isInteger(n) ? String(n) : n.toFixed(1));
const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;
const priceLabel = (p) => (p ? "€".repeat(p) : "");
const mapUrl = (p) => `https://www.openstreetmap.org/search?query=${encodeURIComponent([p.name, p.address].filter(Boolean).join(", "))}`;
const photoUrl = (ph) => `${API}/photos/${encodeURIComponent(ph.file)}`;

function toRoman(n) {
    const map = [[10, "X"], [9, "IX"], [5, "V"], [4, "IV"], [1, "I"]];
    if (n >= 40) return String(n);
    let out = "";
    for (const [value, numeral] of map) {
        while (n >= value) { out += numeral; n -= value; }
    }
    return out;
}

function ago(iso) {
    if (!iso) return "";
    const s = (Date.now() - new Date(iso)) / 1000;
    if (s < 60) return "just now";
    for (const [unit, sec] of [["year", 31536000], ["month", 2592000], ["week", 604800], ["day", 86400], ["hour", 3600], ["minute", 60]]) {
        if (s >= sec) return `${plural(Math.floor(s / sec), unit)} ago`;
    }
    return "";
}

const lastActivity = (p) => p.ratings.reduce((max, r) => {
    const t = r.updatedAt || r.createdAt || "";
    return t > max ? t : max;
}, "");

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

const myRating = (p) => (session ? p.ratings.find(r => isMe(r.reviewer)) : undefined);
const onWishlist = (p) => wishlist.includes(pKey(p));

function findPizzeria(name) {
    const key = norm(name);
    return lastData?.find(p => norm(p.name) === key);
}

/** A themed icon (slice or d20) as an inline SVG, used for placeholders. */
function themeIcon(cls) {
    const svg = scoreIcon();
    svg.setAttribute("class", cls);
    return svg;
}

function reviewItem(p, r) {
    const mine = isMe(r.reviewer);
    if (mine && editingReview === pKey(p)) return reviewEditor(p, r);
    return h("li", { class: "review" },
        h("div", { class: "review-head" },
            h("span", { class: "reviewer" }, r.reviewer, mine ? h("span", { class: "you", text: " (you)" }) : null),
            h("span", { class: "review-score", text: `${r.score}/${MAX_SCORE}` }),
            (r.updatedAt || r.createdAt)
                ? h("span", { class: "review-date", text: ago(r.updatedAt || r.createdAt) + (r.updatedAt ? " (edited)" : "") })
                : null
        ),
        r.comment
            ? h("p", { class: "comment", text: r.comment })
            : h("p", { class: "comment empty", text: "No comment" }),
        mine
            ? h("div", { class: "review-actions" },
                h("button", { type: "button", class: "link-btn", text: "Edit my rating", onclick: () => { editingReview = pKey(p); toggledPizzerias.set(p.name, true); refreshBoard(); } }),
                h("button", { type: "button", class: "link-btn", text: "Delete my rating", onclick: () => deleteRating(p.name) }))
            : isAdmin
                ? h("div", { class: "review-actions" },
                    h("button", { type: "button", class: "link-btn admin", text: "Remove (admin)", onclick: () => adminDeleteRating(p.name, r.reviewer) }))
                : null
    );
}

/** Your own rating, edited in place: score + comment, without going to the form. */
function reviewEditor(p, r) {
    let score = r.score;
    const buttons = Array.from({ length: MAX_SCORE }, (_, i) => h("button", {
        type: "button",
        class: `mini-score${i < score ? " is-on" : ""}`,
        "aria-label": `${i + 1}: ${theme().scoreWords[i + 1]}`,
        title: theme().scoreWords[i + 1],
        onclick: () => {
            score = i + 1;
            buttons.forEach((b, j) => b.classList.toggle("is-on", j < score));
            word.textContent = `${score}: ${theme().scoreWords[score]}`;
        },
    }, scoreIcon(), h("span", { text: i + 1 })));
    const word = h("span", { class: "score-word", text: `${score}: ${theme().scoreWords[score]}` });
    const comment = h("textarea", { rows: "3", maxlength: "500", "aria-label": "Your comment" });
    comment.value = r.comment;
    const save = async () => {
        try {
            await api("/rating", { method: "POST", ...jsonBody({ pizzeria: p.name, city, score, comment: comment.value.trim() }) });
            editingReview = null;
            showMessage(`Rating updated for ${p.name}.`, "success");
            await loadPizzerias();
        } catch (err) {
            showMessage(`Rating not saved: ${err.message}`, "error");
        }
    };
    return h("li", { class: "review review-editing" },
        h("div", { class: "review-head" }, h("span", { class: "reviewer", text: "Edit your rating" }), word),
        h("div", { class: "mini-scores" }, buttons),
        comment,
        h("div", { class: "review-actions" },
            h("button", { type: "button", class: "mini-save", text: "Save", onclick: save }),
            h("button", { type: "button", class: "link-btn", text: "Cancel", onclick: () => { editingReview = null; refreshBoard(); } }))
    );
}

/** Ratings, photos, details and actions of one pizzeria (used in the list and the hero). */
function pizzeriaDetails(p) {
    const ratings = [...p.ratings].sort((a, b) => b.score - a.score);
    const mine = myRating(p);

    const photos = h("div", { class: "photos" },
        p.photos?.map(ph => h("figure", { class: "photo" },
            h("a", { href: photoUrl(ph), target: "_blank", rel: "noopener" },
                h("img", { src: photoUrl(ph), alt: `Photo of ${p.name} by ${ph.by}`, loading: "lazy" })),
            h("figcaption", { text: ph.by }),
            isMe(ph.by) || isAdmin
                ? h("button", { type: "button", class: "photo-del", "aria-label": "Delete photo", title: "Delete photo", text: "×", onclick: () => deletePhoto(p.name, ph.id) })
                : null
        )),
        h("button", { type: "button", class: "photo photo-add", onclick: () => requireSignIn(() => pickPhoto(p.name)) },
            h("span", { "aria-hidden": "true", text: "+" }), h("small", { text: "Add photo" }))
    );

    const info = h("p", { class: "info-row" },
        h("a", { href: mapUrl(p), target: "_blank", rel: "noopener", class: "link-btn", text: "📍 Map" }),
        h("button", { type: "button", class: "link-btn", text: "✎ Edit details", onclick: () => requireSignIn(() => openDetails(p.name)) }),
        isAdmin ? h("button", { type: "button", class: "link-btn admin", text: "Rename", onclick: () => openAdmin("rename", p.name) }) : null,
        isAdmin ? h("button", { type: "button", class: "link-btn admin", text: "Merge…", onclick: () => openAdmin("merge", p.name) }) : null,
        isAdmin ? h("button", { type: "button", class: "link-btn admin", text: "Delete pizzeria", onclick: () => adminDeletePizzeria(p.name) }) : null
    );

    const details = h("details", { class: "entry-details" },
        h("summary", { text: plural(ratings.length, "rating") + (p.photos?.length ? ` · ${plural(p.photos.length, "photo")}` : "") }),
        info,
        photos,
        h("ul", { class: "reviews" }, ratings.map(r => reviewItem(p, r))),
        mine ? null : h("button", { type: "button", class: "rate-this", text: `Rate ${p.name}`, onclick: () => prefill(p.name) })
    );
    details.open = toggledPizzerias.has(p.name) ? toggledPizzerias.get(p.name) : prefs.expandRatings;
    details.addEventListener("toggle", () => toggledPizzerias.set(p.name, details.open));
    return details;
}

function wishButton(p, withLabel = false) {
    const wished = onWishlist(p);
    return h("button", {
        type: "button", class: `wish${wished ? " is-on" : ""}${withLabel ? " with-label" : ""}`, "aria-pressed": String(wished),
        title: wished ? "On your want-to-try list" : "Add to want to try",
        "aria-label": wished ? `Remove ${p.name} from want to try` : `Add ${p.name} to want to try`,
        onclick: () => requireSignIn(() => toggleWish(p.name)),
    }, wished ? "★" : "☆", withLabel ? (wished ? " On your list" : " Want to try") : null);
}

function metaLine(p) {
    const meta = [p.address, priceLabel(p.price), p.hours].filter(Boolean);
    return meta.length ? h("p", { class: "entry-meta", text: meta.join(" · ") }) : null;
}

function tagList(p) {
    return p.tags?.length ? h("p", { class: "tags" }, p.tags.map(t => h("span", { class: "tag", text: t }))) : null;
}

function renderPizzeria(p) {
    const mine = myRating(p);
    const rankText = theme().romanRanks ? toRoman(p.rank) : String(p.rank);
    const cover = p.photos?.[0];

    return h("li", { class: `entry${p.rank === 1 ? " is-top" : ""}` },
        h("span", { class: "rank", "aria-label": `Rank ${p.rank}`, text: rankText }),
        h("div", { class: "entry-main" },
            h("div", { class: "entry-head" },
                h("div", { class: "entry-title" },
                    cover
                        ? h("img", { class: "thumb", src: photoUrl(cover), alt: "", loading: "lazy" })
                        : h("span", { class: "thumb thumb-empty", "aria-hidden": "true" }, themeIcon("thumb-icon")),
                    h("h3", { class: "entry-name" }, p.name, wishButton(p))
                ),
                h("span", { class: "entry-score" },
                    scoreMeter(p.average),
                    h("strong", { class: "avg", text: formatScore(p.average) })
                )
            ),
            metaLine(p),
            tagList(p),
            session && !mine
                ? h("button", { type: "button", class: "todo", text: "Not rated by you yet", onclick: () => prefill(p.name) })
                : null,
            pizzeriaDetails(p)
        )
    );
}

/** The current number one, big, above the list (default view only). */
function renderHero(p) {
    els.hero.hidden = !p;
    if (!p) {
        els.hero.replaceChildren();
        return;
    }
    const cover = p.photos?.[0];
    const mine = myRating(p);
    const media = cover
        ? h("div", { class: "hero-media", role: "img", "aria-label": `Photo of ${p.name}` })
        : h("div", { class: "hero-media is-empty" }, themeIcon("hero-icon"));
    // Set via CSSOM: the CSP forbids style="" attributes, not style properties.
    if (cover) media.style.backgroundImage = `url("${photoUrl(cover)}")`;
    els.hero.replaceChildren(
        media,
        h("div", { class: "hero-body" },
            h("p", { class: "hero-kicker", text: `Best pizza in ${city} right now` }),
            h("h3", { class: "hero-name", text: p.name }),
            metaLine(p),
            h("div", { class: "hero-score" },
                h("strong", { class: "hero-avg", text: formatScore(p.average) }),
                h("span", { class: "hero-of" }, `out of ${MAX_SCORE}`, h("br"), `from ${plural(p.ratings.length, "rating")}`)
            ),
            scoreMeter(p.average),
            tagList(p),
            h("div", { class: "hero-actions" },
                h("button", { type: "button", class: "submit hero-rate", text: mine ? theme().copy.update : theme().copy.submit, onclick: () => prefill(p.name) }),
                wishButton(p, true)
            ),
            pizzeriaDetails(p)
        )
    );
}

function filtered(ranked) {
    const q = els.search.value.trim().toLowerCase();
    return ranked.filter(p => {
        if (q && ![p.name, p.address, p.hours, ...(p.tags || [])].join(" ").toLowerCase().includes(q)) return false;
        if (filter === "wishlist") return onWishlist(p);
        if (filter === "rated") return !!myRating(p);
        if (filter === "unrated") return !myRating(p);
        return true;
    });
}

function sorted(list) {
    const by = els.sort.value;
    const copy = [...list];
    if (by === "ratings") copy.sort((a, b) => b.ratings.length - a.ratings.length || a.rank - b.rank);
    if (by === "recent") copy.sort((a, b) => lastActivity(b).localeCompare(lastActivity(a)) || a.rank - b.rank);
    if (by === "name") copy.sort((a, b) => a.name.localeCompare(b.name));
    if (by === "price") copy.sort((a, b) => (a.price || 9) - (b.price || 9) || a.rank - b.rank);
    return copy; // "score": already in rank order
}

function renderSummary(data) {
    const total = data.reduce((n, p) => n + p.ratings.length, 0);
    if (!data.length) {
        els.summary.textContent = `No pizzerias in ${city} yet. Rate the first one!`;
        return;
    }
    let text = `${plural(data.length, "pizzeria")} in ${city} and ${plural(total, "rating")} so far.`;
    if (session) {
        const mine = data.filter(p => myRating(p)).length;
        text += mine === data.length ? ` You've rated all of them, ${session.name}.` : ` You've rated ${mine} of them, ${session.name}.`;
        const wish = data.filter(onWishlist).length;
        if (wish) text += ` ${wish} on your want-to-try list.`;
    } else {
        text += " Scored 1 to 6.";
    }
    els.summary.textContent = text;
}

function renderBoard(data) {
    if (data.length === 0) {
        els.showMore.hidden = true;
        els.list.replaceChildren(h("li", { class: "placeholder" },
            h("strong", { text: `No pizzerias in ${city} yet.` }), " Rate the last pizza you had there."));
        renderHero(null);
        return;
    }
    const ranked = rankPizzerias(data);
    const shown = sorted(filtered(ranked));
    // Top 5 + "show more" only in the default view, so search and filters always show every match.
    const defaultView = filter === "all" && !els.search.value.trim() && els.sort.value === "score";

    if (!shown.length) {
        renderHero(null);
        els.showMore.hidden = true;
        const text = filter === "wishlist" ? "Your want-to-try list is empty. Tap ☆ next to a pizzeria to add it."
            : filter === "rated" ? "You haven't rated a pizzeria yet."
            : filter === "unrated" ? "You've rated every pizzeria. Time to find a new one!"
            : "No pizzeria matches your search.";
        els.list.replaceChildren(h("li", { class: "placeholder", text }));
        return;
    }
    // The number one gets the hero spot (default view only); the list then starts at rank 2.
    const hero = defaultView && shown[0]?.rank === 1 ? shown[0] : null;
    renderHero(hero);
    const rows = hero ? shown.slice(1) : shown;
    els.list.replaceChildren(...rows.map(p => {
        const item = renderPizzeria(p);
        // Ties on the cut-off rank stay visible, so "top 5" never splits a shared place.
        if (defaultView && p.rank > TOP_COUNT) item.classList.add("is-extra");
        return item;
    }));
    updateShowMore(defaultView ? ranked.filter(p => p.rank > TOP_COUNT).length : 0);
}

function refreshBoard() {
    if (!lastData) return;
    renderSummary(lastData);
    renderBoard(lastData);
}

async function loadPizzerias() {
    els.list.setAttribute("aria-busy", "true");
    try {
        lastData = await api(`/pizzerias?${cityQ()}`);
        els.names.replaceChildren(...lastData.map(p => h("option", { value: p.name })));
        refreshBoard();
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
    if (showAll) els.list.querySelector(".is-extra summary")?.focus({ preventScroll: true });
}

function setFilter(value) {
    filter = value;
    els.filters.querySelectorAll(".chip").forEach(c => {
        const on = c.dataset.filter === value;
        c.classList.toggle("is-on", on);
        c.setAttribute("aria-pressed", String(on));
    });
    renderBoard(lastData || []);
}

/* ---------- actions on a pizzeria ---------- */

async function deleteRating(name) {
    if (!confirm(`Delete your rating for ${name}?`)) return;
    try {
        await api(`/rating?${q(name)}`, { method: "DELETE" });
        showMessage(`Your rating for ${name} was deleted.`, "success");
        await loadPizzerias();
    } catch (err) {
        showMessage(`Rating not deleted: ${err.message}`, "error");
    }
}

async function toggleWish(name) {
    const p = findPizzeria(name);
    const on = !(p && onWishlist(p));
    try {
        const res = await api(`/wishlist?${q(name)}`, { method: on ? "PUT" : "DELETE" });
        wishlist = res.wishlist;
        refreshBoard();
        showMessage(on ? `${name} is on your want-to-try list.` : `${name} is off your want-to-try list.`, "success");
    } catch (err) {
        showMessage(err.message, "error");
    }
}

function openDetails(name) {
    const p = findPizzeria(name);
    if (!p) return;
    editingPizzeria = p.name;
    els.detailsTitle.textContent = `Details for ${p.name}`;
    els.detailsMessage.hidden = true;
    els.dAddress.value = p.address || "";
    els.dPrice.value = String(p.price || 0);
    els.dHours.value = p.hours || "";
    els.dTags.value = (p.tags || []).join(", ");
    els.details.showModal();
    els.dAddress.focus();
}

async function onDetailsSubmit(e) {
    e.preventDefault();
    const body = {
        address: els.dAddress.value,
        price: Number(els.dPrice.value),
        hours: els.dHours.value,
        tags: els.dTags.value.split(",").map(t => t.trim()).filter(Boolean),
    };
    try {
        await api(`/pizzeria?name=${encodeURIComponent(editingPizzeria)}&${cityQ()}`, { method: "PATCH", ...jsonBody(body) });
        els.details.close();
        toggledPizzerias.set(editingPizzeria, true);
        showMessage(`Details for ${editingPizzeria} saved.`, "success");
        await loadPizzerias();
    } catch (err) {
        showIn(els.detailsMessage, err.message, "error");
    }
}

function pickPhoto(name) {
    photoTarget = name;
    els.photoInput.click();
}

// Phone photos are huge: shrink to max 1600px JPEG in the browser before uploading.
async function shrinkImage(file) {
    const bitmap = await createImageBitmap(file).catch(() => null);
    if (!bitmap) throw new Error("Could not read that image.");
    const scale = Math.min(1, 1600 / Math.max(bitmap.width, bitmap.height));
    const canvas = document.createElement("canvas");
    canvas.width = Math.round(bitmap.width * scale);
    canvas.height = Math.round(bitmap.height * scale);
    canvas.getContext("2d").drawImage(bitmap, 0, 0, canvas.width, canvas.height);
    return new Promise((resolve) => canvas.toBlob(resolve, "image/jpeg", 0.85));
}

async function uploadPhoto(name, file) {
    try {
        showMessage("Uploading photo…", "info");
        const blob = await shrinkImage(file);
        await api(`/photos?${q(name)}`, { method: "POST", headers: { "Content-Type": "image/jpeg" }, body: blob });
        toggledPizzerias.set(name, true);
        showMessage(`Photo added to ${name}.`, "success");
        await loadPizzerias();
    } catch (err) {
        showMessage(`Photo not added: ${err.message}`, "error");
    }
}

async function deletePhoto(name, id) {
    if (!confirm("Delete this photo?")) return;
    try {
        await api(`/photos?${q(name)}&id=${encodeURIComponent(id)}`, { method: "DELETE" });
        showMessage("Photo deleted.", "success");
        await loadPizzerias();
    } catch (err) {
        showMessage(`Photo not deleted: ${err.message}`, "error");
    }
}

/* ---------- city ---------- */

function setCity(next, { reload = true } = {}) {
    next = next.trim().replace(/\s+/g, " ");
    if (!next) return;
    // Use the spelling the server already knows ("ulm" -> "Ulm").
    const known = [...els.cityList.options].map(o => o.value).find(c => norm(c) === norm(next));
    city = known || next.replace(/(^|[\s-])\S/g, c => c.toUpperCase()); // "neu-ulm" -> "Neu-Ulm"
    store(localStorage, CITY_KEY, city);
    els.cityName.textContent = city;
    els.cityInput.value = city;
    els.exportCity.textContent = city;
    els.exportPizzerias.href = `${API}/export/pizzerias.csv?${cityQ()}`;
    els.exportRatings.href = `${API}/export/ratings.csv?${cityQ()}`;
    document.title = `Cheesy Critics · ${city}`;
    renderCityChips();
    if (reload) {
        toggledPizzerias.clear();
        loadPizzerias();
    }
}

let knownCities = [];

function renderCityChips() {
    els.cityChips.replaceChildren(...knownCities.map(c => h("button", {
        type: "button",
        class: `chip${norm(c.city) === norm(city) ? " is-on" : ""}`,
        text: `${c.city} (${c.count})`,
        onclick: () => setCity(c.city),
    })));
}

async function loadCities() {
    try {
        const res = await api("/cities");
        knownCities = res.cities || [];
        els.cityList.replaceChildren(...knownCities.map(c => h("option", { value: c.city })));
        if (!city) city = res.defaultCity;
    } catch { /* keep what we have */ }
    if (!city) city = "Ulm";
}

/* ---------- admin ---------- */

function openAdmin(kind, name) {
    adminAction = { kind, name };
    els.adminMessage.hidden = true;
    els.adminRenameField.hidden = kind !== "rename";
    els.adminMergeField.hidden = kind !== "merge";
    if (kind === "rename") {
        els.adminTitle.textContent = `Rename ${name}`;
        els.adminIntro.textContent = "Fix a typo or use the official name. Ratings, photos and want-to-try lists move along.";
        els.adminNewName.value = name;
        els.adminSubmit.textContent = "Rename";
    } else {
        els.adminTitle.textContent = `Merge ${name}`;
        els.adminIntro.textContent = `${name} is a duplicate? Its ratings, photos and details move into the pizzeria you pick, then ${name} is removed. If someone rated both, their newer rating is kept.`;
        els.adminMergeInto.replaceChildren(...lastData.filter(p => p.name !== name).map(p => h("option", { value: p.name, text: p.name })));
        els.adminSubmit.textContent = "Merge";
    }
    els.admin.showModal();
    (kind === "rename" ? els.adminNewName : els.adminMergeInto).focus();
}

async function onAdminSubmit(e) {
    e.preventDefault();
    const { kind, name } = adminAction;
    try {
        if (kind === "rename") {
            const newName = els.adminNewName.value.trim();
            await api("/admin/rename", { method: "POST", ...jsonBody({ city, name, newName }) });
            showMessage(`${name} is now called ${newName}.`, "success");
        } else {
            const into = els.adminMergeInto.value;
            const res = await api("/admin/merge", { method: "POST", ...jsonBody({ city, from: name, into }) });
            showMessage(`${name} was merged into ${into}.` + (res.duplicateRatings ? ` ${plural(res.duplicateRatings, "person")} had rated both; their newer rating was kept.` : ""), "success");
        }
        els.admin.close();
        await loadPizzerias();
    } catch (err) {
        showIn(els.adminMessage, err.message, "error");
    }
}

async function adminDeletePizzeria(name) {
    if (!confirm(`Delete ${name} with all its ratings and photos? This can't be undone.`)) return;
    try {
        await api(`/admin/pizzeria?name=${encodeURIComponent(name)}&${cityQ()}`, { method: "DELETE" });
        showMessage(`${name} was deleted.`, "success");
        await loadPizzerias();
    } catch (err) {
        showMessage(`Not deleted: ${err.message}`, "error");
    }
}

async function adminDeleteRating(name, reviewer) {
    if (!confirm(`Remove ${reviewer}'s rating for ${name}?`)) return;
    try {
        await api(`/rating?${q(name)}&reviewer=${encodeURIComponent(reviewer)}`, { method: "DELETE" });
        showMessage(`${reviewer}'s rating for ${name} was removed.`, "success");
        await loadPizzerias();
    } catch (err) {
        showMessage(`Not removed: ${err.message}`, "error");
    }
}

/* ---------- theme switching ---------- */

function applyTheme(name, { animate = false } = {}) {
    if (!THEMES[name]) name = DEFAULT_THEME;
    currentTheme = name;
    const t = theme();

    document.documentElement.dataset.theme = name;
    els.themeColor.setAttribute("content", t.themeColor);
    $(`theme-${name}`).checked = true;

    document.querySelectorAll("[data-copy]").forEach(el => {
        const text = t.copy[el.dataset.copy];
        if (text != null && el !== els.submit) el.textContent = text;
    });
    updateSubmitLabel();
    renderLogin();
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
    store(localStorage, THEME_KEY, e.target.value);
    applyTheme(e.target.value, { animate: true });
}

/* ---------- settings menu ---------- */

function openSettings() {
    els.prefShowAll.checked = prefs.showAll;
    els.prefExpand.checked = prefs.expandRatings;
    els.cityInput.value = city;
    renderAccount();
    renderCityChips();
    els.settings.showModal();
    loadCities().then(renderCityChips);
}

/* ---------- rating form ---------- */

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
    $("rate").scrollIntoView({ behavior: reducedMotion() ? "auto" : "smooth", block: "start" });
    els.form.querySelector('input[name="score"]').focus({ preventScroll: true });
}

function showIn(box, text, type) {
    box.textContent = text;
    box.className = `message is-${type}`;
    box.hidden = false;
}

function showMessage(text, type) {
    showIn(els.message, text, type);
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
    if (!selectedScore()) return fieldError(els.form.querySelector('input[name="score"]'), "Pick a score from 1 to 6.");
    return true;
}

async function onSubmit(e) {
    e.preventDefault();
    if (!validate()) return;
    if (!session) return openLogin("signin", () => els.form.requestSubmit()); // sign in, then finish the rating

    const payload = {
        pizzeria: els.pizzeria.value.trim(),
        city,
        score: selectedScore(),
        comment: els.comment.value.trim(),
    };

    submitting = true;
    els.submit.disabled = true;
    els.submit.textContent = theme().copy.submitting;
    try {
        const result = await api("/rating", { method: "POST", ...jsonBody(payload) });
        const verb = result.status === "rating updated" ? "updated" : "added";
        showMessage(`Rating ${verb} for ${payload.pizzeria}.`, "success");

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
        for (const input of [els.loginPin, els.loginNewPin, els.loginNewPinRepeat]) {
            input.minLength = pinRule.min;
            input.maxLength = pinRule.max;
        }
        els.pinRule.textContent = `(${pinRule.min}–${pinRule.max} digits)`;
    } catch { /* keep the defaults */ }
}

/* ---------- start ---------- */

function closeOnBackdrop(dialog) {
    dialog.addEventListener("click", (e) => { if (e.target === dialog) dialog.close(); });
}

async function init() {
    buildScorePicker();
    renderAccount();

    document.querySelectorAll('input[name="theme"]').forEach(r => r.addEventListener("change", onThemeChange));
    applyTheme(currentTheme);

    // rating form + account
    els.form.addEventListener("submit", onSubmit);
    els.pizzeria.addEventListener("input", updateSubmitLabel);
    els.comment.addEventListener("input", updateCounter);
    els.signOut.addEventListener("click", signOut);
    els.changePin.addEventListener("click", () => openLogin("change"));
    els.formSignIn.addEventListener("click", () => openLogin("signin"));

    // leaderboard tools
    els.search.addEventListener("input", () => renderBoard(lastData || []));
    els.sort.addEventListener("change", () => renderBoard(lastData || []));
    els.filters.addEventListener("click", (e) => {
        const chip = e.target.closest("[data-filter]");
        if (!chip) return;
        const value = chip.dataset.filter;
        if (value === "all") setFilter(value);
        else requireSignIn(() => setFilter(value));
    });
    els.showMore.addEventListener("click", toggleShowAll);

    // settings
    els.settingsBtn.addEventListener("click", openSettings);
    closeOnBackdrop(els.settings);
    els.prefShowAll.addEventListener("change", () => {
        prefs.showAll = showAll = els.prefShowAll.checked;
        store(localStorage, PREFS_KEY, prefs);
        updateShowMore(Number(els.showMore.dataset.extra || 0));
    });
    els.prefExpand.addEventListener("change", () => {
        prefs.expandRatings = els.prefExpand.checked;
        toggledPizzerias.clear();
        store(localStorage, PREFS_KEY, prefs);
        if (lastData) renderBoard(lastData);
    });
    els.settingsChangePin.addEventListener("click", () => { els.settings.close(); openLogin("change"); });
    els.settingsSignOut.addEventListener("click", () => {
        els.settings.close();
        if (session) signOut();
        else openLogin("signin");
    });

    // city
    els.cityBtn.addEventListener("click", () => { openSettings(); els.cityInput.focus(); els.cityInput.select(); });
    els.citySwitch.addEventListener("click", () => setCity(els.cityInput.value));
    els.cityInput.addEventListener("keydown", (e) => {
        if (e.key === "Enter") { e.preventDefault(); setCity(els.cityInput.value); }
    });

    // admin
    els.adminForm.addEventListener("submit", onAdminSubmit);
    $("admin-close").addEventListener("click", () => els.admin.close());
    closeOnBackdrop(els.admin);

    // login dialog
    els.loginForm.addEventListener("submit", onLoginSubmit);
    els.loginSkip.addEventListener("click", skipLogin);
    els.login.addEventListener("cancel", () => { if (loginMode === "signin") store(sessionStorage, SKIP_LOGIN_KEY, "1"); afterLogin = null; });
    els.loginName.addEventListener("input", () => {
        // Typing another name after "PIN still 0000" starts over with a normal sign-in.
        if (loginMode === "required" && norm(els.loginName.value) !== pinChangeFor) {
            loginMode = "signin";
            renderLogin();
            els.loginMessage.hidden = true;
        }
    });

    // details dialog + photos
    els.detailsForm.addEventListener("submit", onDetailsSubmit);
    $("details-close").addEventListener("click", () => els.details.close());
    closeOnBackdrop(els.details);
    els.photoInput.addEventListener("change", () => {
        const file = els.photoInput.files[0];
        els.photoInput.value = "";
        if (file && photoTarget) uploadPhoto(photoTarget, file);
    });

    await loadSettings();
    await loadCities();
    setCity(city, { reload: false });
    if (session) await loadMe();
    await loadPizzerias();
    // Ask who's there when the app opens, unless they chose "Just look around" in this tab.
    if (!session && !loadJSON(sessionStorage, SKIP_LOGIN_KEY, null)) openLogin("signin");
}

init();
