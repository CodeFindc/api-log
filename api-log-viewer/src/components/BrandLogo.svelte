<script lang="ts">
  // Offline inline SVG brand mark: "AI Gateway Prism & Laser Trace".
  // Zero external resources; works in both dark and light themes under strict CSP.

  interface Props {
    /** Rendered width & height in CSS pixels (default 22). */
    size?: number;
  }

  let { size = 22 }: Props = $props();
</script>

<svg
  class="brand-logo"
  width={size}
  height={size}
  viewBox="0 0 32 32"
  fill="none"
  xmlns="http://www.w3.org/2000/svg"
  aria-hidden="true"
>
  <defs>
    <!-- Incoming raw request beam -->
    <linearGradient id="apilog-beam-in" x1="1.5" y1="13.5" x2="12" y2="12.2" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#38bdf8" stop-opacity="0.25" />
      <stop offset="65%" stop-color="#38bdf8" stop-opacity="0.95" />
      <stop offset="100%" stop-color="#e0f2fe" stop-opacity="1" />
    </linearGradient>

    <!-- 3D translucent glass prism faces -->
    <linearGradient id="apilog-prism-left" x1="8" y1="5" x2="16" y2="20" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#38bdf8" stop-opacity="0.34" />
      <stop offset="100%" stop-color="#0d9488" stop-opacity="0.16" />
    </linearGradient>
    <linearGradient id="apilog-prism-right" x1="16" y1="3.5" x2="22.5" y2="19" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#e0f2fe" stop-opacity="0.42" />
      <stop offset="55%" stop-color="#2dd4bf" stop-opacity="0.22" />
      <stop offset="100%" stop-color="#3b82f6" stop-opacity="0.18" />
    </linearGradient>
    <linearGradient id="apilog-prism-edge" x1="16" y1="3" x2="16" y2="21" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#a5f3fc" />
      <stop offset="55%" stop-color="#2dd4bf" />
      <stop offset="100%" stop-color="#60a5fa" />
    </linearGradient>
    <linearGradient id="apilog-dispersion" x1="11.5" y1="12.2" x2="21" y2="16.5" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#ffffff" stop-opacity="0.5" />
      <stop offset="100%" stop-color="#2dd4bf" stop-opacity="0.12" />
    </linearGradient>
  </defs>

  <!-- Left incoming raw request laser beam -->
  <line
    x1="1.5"
    y1="13.6"
    x2="11.6"
    y2="12.2"
    stroke="#38bdf8"
    stroke-opacity="0.28"
    stroke-width="3.2"
    stroke-linecap="round"
  />
  <line
    x1="1.5"
    y1="13.6"
    x2="11.6"
    y2="12.2"
    stroke="url(#apilog-beam-in)"
    stroke-width="1.5"
    stroke-linecap="round"
  />

  <!-- 3D translucent glass prism (AI Gateway) -->
  <!-- Left glass facet -->
  <polygon points="16,3.2 7.4,18.6 15.6,20.6" fill="url(#apilog-prism-left)" />
  <!-- Right glass facet -->
  <polygon points="16,3.2 15.6,20.6 22.8,17.0" fill="url(#apilog-prism-right)" />
  <!-- Internal light dispersion wedge -->
  <polygon points="11.6,12.2 19.9,13.6 18.6,16.5 16.8,18.9" fill="url(#apilog-dispersion)" />

  <!-- Subtle back depth edge -->
  <line
    x1="7.4"
    y1="18.6"
    x2="22.8"
    y2="17.0"
    stroke="#38bdf8"
    stroke-opacity="0.28"
    stroke-width="0.75"
    stroke-dasharray="1.8 1.4"
  />
  <!-- Center 3D crystal ridge -->
  <line
    x1="16"
    y1="3.2"
    x2="15.6"
    y2="20.6"
    stroke="#e0f2fe"
    stroke-opacity="0.65"
    stroke-width="0.95"
    stroke-linecap="round"
  />
  <!-- Outer prism silhouette -->
  <polygon
    points="16,3.2 7.4,18.6 15.6,20.6 22.8,17.0"
    stroke="url(#apilog-prism-edge)"
    stroke-width="1.25"
    stroke-linejoin="round"
  />

  <!-- Refraction entry highlight -->
  <circle cx="11.6" cy="12.2" r="2.3" fill="#2dd4bf" fill-opacity="0.32" />
  <circle cx="11.6" cy="12.2" r="1.05" fill="#ffffff" />

  <!-- Bottom-right segmented colorful Laser Trace streams -->
  <!-- Track 1: Teal (#2dd4bf) -->
  <line
    x1="20.2"
    y1="14.0"
    x2="30.4"
    y2="20.2"
    stroke="#2dd4bf"
    stroke-width="1.8"
    stroke-linecap="round"
    stroke-dasharray="3.2 2.2 2.4 2.2 1.4 2"
  />
  <!-- Track 2: Sky Blue (#60a5fa) -->
  <line
    x1="18.8"
    y1="16.7"
    x2="29.0"
    y2="25.3"
    stroke="#60a5fa"
    stroke-width="1.8"
    stroke-linecap="round"
    stroke-dasharray="2.4 2.1 3.5 2.1 1.6 2"
  />
  <!-- Track 3: Amber (#f59e0b) -->
  <line
    x1="17.0"
    y1="19.2"
    x2="25.2"
    y2="29.4"
    stroke="#f59e0b"
    stroke-width="1.8"
    stroke-linecap="round"
    stroke-dasharray="2.0 2.0 3.1 2.0 2.0 2"
  />
</svg>

<style>
  .brand-logo {
    display: block;
    flex: none;
  }
</style>
