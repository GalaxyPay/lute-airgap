import { defineConfig } from "vitepress";

// Served from GitHub Pages at https://airgap.lute.app (see public/CNAME), so
// no base path.
const BASE = "/";
const SITE_URL = "https://airgap.lute.app";
const DESCRIPTION =
  "Keep the keys to your Algorand accounts offline, on a computer started from a USB stick or on a phone kept for nothing else.";

export default defineConfig({
  title: "Lute Airgap",
  description: DESCRIPTION,
  lang: "en-US",
  base: BASE,
  cleanUrls: true,
  lastUpdated: true,
  head: [
    [
      "link",
      { rel: "icon", type: "image/svg+xml", href: `${BASE}favicon.svg` },
    ],
    ["meta", { name: "theme-color", content: "#7e4a94" }],
    ["meta", { property: "og:type", content: "website" }],
    ["meta", { property: "og:site_name", content: "Lute Airgap" }],
    ["meta", { property: "og:locale", content: "en_US" }],
    // Link previews. The image is 1200x630, drawn by docs/graphics/build.sh,
    // and must be an absolute URL.
    ["meta", { property: "og:image", content: `${SITE_URL}/og-image.png` }],
    ["meta", { property: "og:image:type", content: "image/png" }],
    ["meta", { property: "og:image:width", content: "1200" }],
    ["meta", { property: "og:image:height", content: "630" }],
    [
      "meta",
      {
        property: "og:image:alt",
        content: "Lute's triskelion in asterisks beside the words Lute Airgap",
      },
    ],
    ["meta", { name: "twitter:card", content: "summary_large_image" }],
    ["meta", { name: "twitter:image", content: `${SITE_URL}/og-image.png` }],
  ],
  sitemap: { hostname: `${SITE_URL}/` },
  transformHead({ pageData, title, description }) {
    const path = pageData.relativePath
      .replace(/(^|\/)index\.md$/, "$1")
      .replace(/\.md$/, "");
    const url = `${SITE_URL}/${path}`;
    const desc = description || DESCRIPTION;
    return [
      ["link", { rel: "canonical", href: url }],
      ["meta", { property: "og:url", content: url }],
      ["meta", { property: "og:title", content: title }],
      ["meta", { property: "og:description", content: desc }],
      ["meta", { name: "twitter:title", content: title }],
      ["meta", { name: "twitter:description", content: desc }],
    ];
  },
  themeConfig: {
    logo: "/logo.svg",
    nav: [
      { text: "The stick", link: "/make-the-stick" },
      { text: "The phone", link: "/set-up-the-phone" },
      {
        text: "Releases",
        link: "https://github.com/GalaxyPay/lute-airgap/releases",
      },
    ],
    sidebar: [
      {
        text: "Start Here",
        items: [{ text: "Introduction", link: "/" }],
      },
      {
        text: "The Stick",
        items: [
          { text: "Make the stick", link: "/make-the-stick" },
          { text: "Use the stick", link: "/user-guide" },
        ],
      },
      {
        text: "The Phone",
        items: [
          { text: "Set up a phone", link: "/set-up-the-phone" },
          { text: "Use the phone", link: "/use-the-phone" },
        ],
      },
      {
        text: "Good to Know",
        items: [
          { text: "Staying safe", link: "/safety" },
          { text: "If something goes wrong", link: "/troubleshooting" },
        ],
      },
    ],
    socialLinks: [
      { icon: "github", link: "https://github.com/GalaxyPay/lute-airgap" },
    ],
    search: { provider: "local" },
    editLink: {
      pattern: "https://github.com/GalaxyPay/lute-airgap/edit/main/docs/:path",
      text: "Suggest a change to this page",
    },
    footer: {
      message: "Lute Airgap is open source.",
    },
  },
});
