import DefaultTheme from "vitepress/theme";
import type { Theme } from "vitepress";
import AirgapDemo from "./AirgapDemo.vue";
import "./custom.css";

export default {
  extends: DefaultTheme,
  enhanceApp({ app }) {
    app.component("AirgapDemo", AirgapDemo);
  },
} satisfies Theme;
