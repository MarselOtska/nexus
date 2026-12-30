import tailwindcss from "@tailwindcss/vite";
export default {
  plugins: [tailwindcss()],
  server: {
    proxy: Object.fromEntries(
      [
        "status",
        "summary",
        "history",
        "outage",
        "restore",
        "inject",
        "replay",
        "score",
        "runs",
        "pause-broker",
        "restart-worker",
      ].map((k) => ["/" + k, "http://127.0.0.1:8080"]),
    ),
  },
};
