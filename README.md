# 🧀🍕 Cheesy Critics

Our group's pizzeria leaderboard: rate pizzerias from 1 to 6, see who's on top.

## Features

- 🍕 **Rate Pizzerias**: Submit ratings from 1-6 with optional comments; change your mind any time with **Edit my rating** right under your review
- 🏙️ **Cities**: pizzerias belong to a city (all existing ones to Ulm). Pick yours with 📍 in the header; the same name can exist in different cities
- 🏆 **Number one up top**: the best pizzeria of the city gets a big card with its photo, every pizzeria a thumbnail
- ⚑ **Admins** (set in `backend/config.json`): rename pizzerias, merge duplicates, delete pizzerias, remove any photo or rating
- 🔑 **Name + PIN sign-in**: Nobody can rate in someone else's name; one rating per person and pizzeria (rating again updates it), and you can delete your own
- ⚙️ **Settings file**: Port, data files, PIN rules and allowed origins in `backend/config.json`
- 📱 **Mobile-First Design**: Fully responsive interface optimized for phones and tablets
- 🌐 **Multi-Device Access**: Share ratings across devices on your network
- ⭐ **Smart Sorting**: Pizzerias and ratings sorted by highest scores first
- 🎨 **Three styles**: Tavern (default), Pizza box and Neon
- 🔑 **Sign-in prompt** when you open the app ("Just look around" skips it for this tab)
- 📍 **Pizzeria details**: address, price level, opening hours, tags and a map link (anyone signed in can edit them)
- 📷 **Photos** per pizzeria (shrunk in the browser before upload; only the uploader can delete a photo)
- ★ **Want to try**: your personal list of pizzerias to visit
- 🔎 **Search, filters and sorting**: by name, street or tag; want to try / rated / not rated by me; top rated, most ratings, recently rated, name, cheapest
- 🕑 **Rating dates** ("2 days ago") for ratings made from now on
- 📤 **CSV export** of pizzerias and ratings (settings menu)
- ⚙️ **Settings menu** (top right): pick a style, always show all pizzerias, open every pizzeria's ratings right away, change your PIN or sign out. Remembered per browser
- 🔒 **No third parties**: fonts are bundled, nothing loads from outside
- ✅ **Form Validation**: Client-side validation with helpful error messages
- 🔄 **Loading States**: Visual feedback during form submission
- 📏 **Consistent Sizing**: Uniform form elements across all devices
- 🧹 **Duplicate Prevention**: Automatic normalization of pizzeria names (removes extra spaces, converts to title case)

## Setup and Running

### Prerequisites
- Docker and Docker Compose installed

### Run the Project

```bash
task up          # or: docker compose up --build -d
```

Common tasks (needs [Task](https://taskfile.dev), `brew install go-task`):

| Task | What it does |
|---|---|
| `task up` / `task down` | Start / stop the app |
| `task logs` | Follow container logs |
| `task dev` | Run the backend locally with `go run` |
| `task check` | gofmt check, `go vet` and tests with the race detector |
| `task backup` | Archive ratings + accounts to `backend/data/backups/` |

Run `task` to list everything.

Then open in your browser:
```
http://localhost
```

### Mobile & Tablet Usage

The app is fully optimized for mobile devices with:

- **Responsive Design**: Adapts seamlessly from phones to tablets to desktops
- **Touch-Friendly**: All buttons and inputs meet accessibility standards (44px minimum)
- **No Zoom Issues**: Prevents iOS zoom on form focus with proper font sizing
- **Consistent Layout**: Form elements maintain uniform sizing across all devices
- **Network Sharing**: Access from any device on your WiFi network
- **Fast Loading**: Optimized for mobile connections

**For mobile access**: Other devices on your network can access the app at `http://YOUR_COMPUTER_IP` (find your computer's IP address and share it with others).

The backend listens on `http://localhost:8080`, but only for this computer. Other devices use the frontend on port 80, which forwards `/api` to the backend.

## How to Use

### Adding a Rating

1. Fill in the **Rate a pizzeria** form:
   - **Pizzeria**: pick an existing one from the suggestions or type a new name
   - **Your name** and **PIN** (4–8 digits): only needed the first time on each browser.
     The first person to use a name picks its PIN; after that the name only works with that PIN.
     **Rated before the sign-in existed?** Your name already has an account with the PIN **0000**.
     Sign in with it once; you'll be asked to choose your own PIN right away, and 0000 stops working.
   - **Score**: tap a slice, 1 to 6 (6 is best)
   - **Comment**: optional, up to 500 characters

2. Click **Add rating**. The leaderboard updates right away, and the form shows **Rating as <name>** from now on.

Each person has one rating per pizzeria. Rating the same pizzeria again updates your rating (the button then says **Update rating**).
Open a pizzeria on the leaderboard to see all ratings: yours is marked **(you)**, with **Change your rating** and **Delete my rating**.
Deleting the last rating of a pizzeria removes the pizzeria. **Not you? Sign out** signs out this browser only.
**Change PIN** (next to your name) asks for your current PIN and signs you out on your other devices.
When you're signed in, pizzerias you haven't rated yet are marked **Not rated by you yet**.

After 5 wrong PINs a name is locked for 30 seconds.

### Viewing Ratings

The leaderboard ranks pizzerias by average score (equal averages share a rank). Expand a pizzeria to read every rating and comment.

### Settings

`backend/config.json` holds the backend settings. Every key is optional; unknown keys (typos) stop the backend with an error instead of being ignored.

```json
{
  "addr": ":8080",
  "dataFile": "data/data.json",
  "usersFile": "data/users.json",
  "allowedOrigins": [],
  "defaultCity": "Ulm",
  "admins": ["Szymon"],
  "auth": { "pinMinLength": 4, "pinMaxLength": 8, "maxFailedLogins": 5, "lockoutSeconds": 30 }
}
```

- `allowedOrigins`: other websites allowed to call the API. Leave it empty; the bundled frontend doesn't need it.
- `defaultCity`: city of pizzerias from before cities existed, and what a new visitor sees first (`Ulm`).
- `admins`: names (case-insensitive) that may rename, merge and delete pizzerias and remove any photo or rating. An admin is only as safe as their PIN.
- The environment variables `CONFIG_FILE`, `ADDR`, `DATA_FILE` and `USERS_FILE` override the file (Docker uses them).
- Docker mounts the file read-only: change it, then run `task restart`.

### Data Storage

Ratings and pizzeria details are stored in `backend/data/data.json`, accounts and want-to-try lists in `backend/data/users.json`, photos in `backend/data/photos/`.
Both are **not in Git** (see `.gitignore`), because they contain real names and comments. Use `task backup` to keep copies.
PINs are stored as salted PBKDF2 hashes and sign-in tokens as SHA-256 hashes, so `users.json` contains nothing that lets you sign in directly.

**Takeover of existing ratings:** the first time the backend starts without a finished takeover, it creates an account
for every reviewer in `data.json` with the PIN `0000` and marks it "must change PIN". This happens exactly once
(`users.json` records `"legacyImportDone": true`); names that appear later choose their own PIN, and `0000` is never
accepted as a chosen PIN. Until someone has changed their default PIN, anyone who knows their name could do it first,
so tell everyone to sign in soon. The `backend/data/` directory is mounted into the container, and every save writes a temp file and renames it into place, so the file is never left half-written. If the file is malformed, the backend refuses to start rather than overwrite it.

The server validates every rating: score 1–6, pizzeria name and reviewer required (max 80 / 40 characters), comment max 500 characters.

## Technical Details

- **Frontend**: Plain HTML/CSS/JavaScript
- **Backend**: Go HTTP server
- **API Endpoints** (🔒 = needs `Authorization: Bearer <token>` from `/api/login`):
  - `GET /api/pizzerias?city=Ulm`: pizzerias and ratings of a city; `GET /api/cities`: cities with counts.
    All pizzeria endpoints take `city` (default: `defaultCity`); the rating body takes `"city"`
  - `GET /api/settings`: score range and PIN rules for the frontend
  - `POST /api/login`: `{"name", "pin", "newPin"?}` claims a new name (`201`) or signs in (`200`); returns `{"name", "token"}`.
    With `newPin`, the PIN is changed and all other sign-ins end. Still on `0000` without `newPin`: `403` with `"pinChangeRequired": true`. Wrong PIN `401`, locked `429`
  - `POST /api/logout` 🔒: forget this browser's token
  - `GET /api/me` 🔒: who is signed in
  - `POST /api/rating` 🔒: `{"pizzeria", "score", "comment"}`; the reviewer is the signed-in user. Adds or updates your rating
  - `DELETE /api/rating?pizzeria=<name>` 🔒: delete your rating
  - `PATCH /api/pizzeria?name=<name>` 🔒: `{"address", "price" (0–3), "hours", "tags": []}`
  - `POST /api/photos?pizzeria=<name>` 🔒: raw JPEG/PNG/WebP body (max 8 MB); `DELETE /api/photos?pizzeria=<name>&id=<id>` 🔒 (uploader only)
  - `GET /api/photos/<file>`: a photo
  - `PUT` / `DELETE /api/wishlist?pizzeria=<name>` 🔒: want-to-try list (also returned by `GET /api/me`)
  - `GET /api/export/pizzerias.csv`, `GET /api/export/ratings.csv` (`?city=` optional, empty = all cities)
  - Admin 🔒⚑: `POST /api/admin/rename` `{"city", "name", "newName"}`, `POST /api/admin/merge` `{"city", "from", "into"}`,
    `DELETE /api/admin/pizzeria?name=&city=`, and `DELETE /api/rating?pizzeria=&city=&reviewer=` for someone else's rating
  - Errors are `{"error": "..."}` with status `400`, `401`, `404`, `429` or `500`


