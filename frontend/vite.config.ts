import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

const WAILS_MEDIA_PATHS = [
  "/thumbnails/",
  "/covers/jav/",
  "/avatars/",
  "/highlights/",
  "/preview/",
];

function wailsDevMediaFallback(): Plugin {
  return {
    name: "muse-wails-dev-media-fallback",
    apply: "serve",
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const path = (req.url ?? "").split("?")[0];
        if (!WAILS_MEDIA_PATHS.some((prefix) => path.startsWith(prefix))) {
          next();
          return;
        }
        res.statusCode = 404;
        res.end();
      });
    },
  };
}

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss(), wailsDevMediaFallback()],
});
