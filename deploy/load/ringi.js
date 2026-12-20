// k6 load test for a Ringi stack seeded with the demo tenant.
//
//   make load                                   # against http://localhost:3000
//   RINGI_BASE_URL=https://hr.example.com make load
//
// It models a working morning: employees open the app, look at their day,
// balances and notifications, quote a leave request and check their history;
// managers and HR also open the inbox and "team today".
//
// THRESHOLDS AND LOAD SHAPE ARE PLACEHOLDERS. The owner has not agreed the
// targets yet. Replace them once agreed.
//
// Sign-ins happen once per user in setup(), because the API limits sign-ins
// per address and per account. Raise RINGI_RATE_LIMIT_LOGINS_PER_MINUTE on
// the target, or run k6 from several addresses, if setup is refused.
import http from "k6/http";
import { check, group, sleep } from "k6";
import { Trend } from "k6/metrics";

const BASE = (__ENV.RINGI_BASE_URL || "http://localhost:3000").replace(/\/$/, "");
const API = `${BASE}/api/v1`;
const TENANT = __ENV.RINGI_TENANT || "demo";
const PASSWORD = __ENV.RINGI_DEMO_PASSWORD || "ringi-demo-password";

const employees = ["kavya", "neha", "aditya", "sneha", "rohan", "meera", "omar", "layla", "yusuf", "aisha", "karan", "divya", "suresh", "pooja", "imran", "fatima", "rahul", "ananya", "vikram"];
const managers = ["arjun", "priya", "admin"];

export const options = {
  scenarios: {
    morning: {
      executor: "ramping-vus",
      startVUs: 0,
      // PLACEHOLDER load shape.
      stages: [
        { duration: "30s", target: 20 },
        { duration: "2m", target: 50 },
        { duration: "30s", target: 0 },
      ],
    },
  },
  thresholds: {
    // PLACEHOLDER targets.
    http_req_failed: ["rate<0.01"],
    http_req_duration: ["p(95)<500", "p(99)<1500"],
    "http_req_duration{name:quote}": ["p(95)<800"],
    "http_req_duration{name:team_today}": ["p(95)<800"],
  },
};

const homeTime = new Trend("home_screen_ms", true);

function signIn(who) {
  const res = http.post(`${API}/auth/login`, JSON.stringify({ tenant: TENANT, email: `${who}@demo.ringi.local`, password: PASSWORD }), {
    headers: { "Content-Type": "application/json" },
    tags: { name: "login" },
  });
  if (res.status !== 200) throw new Error(`sign-in as ${who} failed: ${res.status} ${res.body}`);
  return res.json("access_token");
}

export function setup() {
  return {
    employees: employees.map((who) => ({ who, token: signIn(who) })),
    managers: managers.map((who) => ({ who, token: signIn(who) })),
  };
}

function get(token, path, name) {
  const res = http.get(`${API}${path}`, { headers: { Authorization: `Bearer ${token}` }, tags: { name } });
  check(res, { [`${name} 200`]: (r) => r.status === 200 });
  return res;
}

function nextWeekday() {
  const d = new Date();
  d.setUTCDate(d.getUTCDate() + 14 + Math.floor(Math.random() * 60));
  while (d.getUTCDay() === 0 || d.getUTCDay() === 6) d.setUTCDate(d.getUTCDate() + 1);
  return d.toISOString().slice(0, 10);
}

export default function (data) {
  // About one in five sessions is a manager or HR.
  const isManager = Math.random() < 0.2;
  const pool = isManager ? data.managers : data.employees;
  const { token } = pool[Math.floor(Math.random() * pool.length)];

  group("home", () => {
    const start = Date.now();
    get(token, "/auth/session", "session");
    get(token, "/me/checkins", "my_day");
    get(token, "/me/leave-balances", "balances");
    get(token, "/notifications?limit=20", "notifications");
    if (isManager) {
      get(token, "/inbox?limit=20", "inbox");
      get(token, "/team/today?limit=50", "team_today");
    }
    homeTime.add(Date.now() - start);
  });
  sleep(1 + Math.random() * 2);

  group("leave", () => {
    const types = get(token, "/leave-types", "leave_types").json("items") || [];
    get(token, "/leave-requests?limit=20", "my_requests");
    if (types.length > 0) {
      const day = nextWeekday();
      const res = http.post(
        `${API}/leave-requests/quote`,
        JSON.stringify({ leave_type_id: types[0].id, start_date: day, end_date: day }),
        { headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json", "Idempotency-Key": `${__VU}-${__ITER}-${Date.now()}` }, tags: { name: "quote" }, responseCallback: http.expectedStatuses(200, 422) },
      );
      // 422 is a valid answer (for example the date is a holiday).
      check(res, { "quote answered": (r) => r.status === 200 || r.status === 422 });
    }
  });
  sleep(2 + Math.random() * 3);

  group("attendance", () => {
    const now = new Date();
    const from = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 1)).toISOString().slice(0, 10);
    get(token, `/me/attendance?from=${from}&to=${now.toISOString().slice(0, 10)}`, "my_month");
  });
  sleep(1 + Math.random() * 2);
}
