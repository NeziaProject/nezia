// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

// publicFaviconTag embeds the classic Nezia shield mark as a zero-exposure inline favicon.
const publicFaviconTag = `<link rel="icon" type="image/svg+xml" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 64 64' fill='none'%3E%3Crect width='64' height='64' rx='16' fill='%2309090B'/%3E%3Cpath d='M32 10L50 17.5V31.5C50 43.2 42.3 51.4 32 55C21.7 51.4 14 43.2 14 31.5V17.5L32 10Z' fill='%23111114' stroke='%23F5B400' stroke-width='3'/%3E%3Cpath d='M24 39V25L40 39V25' stroke='%23F5B400' stroke-width='3.2' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E">`

// publicBrandMarkSVG renders the classic 28px Nezia shield mark inline without external asset requests.
const publicBrandMarkSVG = `<svg width="28" height="28" viewBox="0 0 64 64" fill="none" aria-hidden="true" style="flex:0 0 auto;border-radius:7px;box-shadow:0 0 0 1px var(--border)"><rect width="64" height="64" rx="16" fill="#09090B"/><path d="M32 10L50 17.5V31.5C50 43.2 42.3 51.4 32 55C21.7 51.4 14 43.2 14 31.5V17.5L32 10Z" fill="#111114" stroke="#F5B400" stroke-width="3"/><path d="M24 39V25L40 39V25" stroke="#F5B400" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round"/></svg>`
