/** Full-page navigation (sign-in redirect, post sign-out reload). A seam so tests can observe it. */
export function goTo(url: string): void {
  window.location.assign(url);
}
