// What the pages of the panel share: their texts, and how they write them.

export const byId = (id) => document.getElementById(id);
export const text = JSON.parse(byId("text").textContent); // in the language of this browser
export const language = document.documentElement.lang;
export const fill = (template, values) => template.replace(/\{(\w+)\}/g, (_, name) => values[name]);

// Rewriting the same text would make screen readers repeat it on every poll.
export function setText(element, words) {
  if (element.textContent !== words) element.textContent = words;
}

export function durationText(seconds) {
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);
  const count = (n, one, many) => fill(n === 1 ? one : many, { n });
  if (minutes < 1) return text.underMinute;
  if (hours < 1) return count(minutes, text.minute, text.minutes);
  if (days < 1) return count(hours, text.hour, text.hours);
  const rest = hours % 24;
  const wholeDays = count(days, text.day, text.days);
  return rest ? fill(text.and, { a: wholeDays, b: count(rest, text.hour, text.hours) }) : wholeDays;
}
