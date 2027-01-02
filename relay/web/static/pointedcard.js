const pointedCard = (stage) => {
  const card = Object.assign(document.createElement("div"), { className: "pointed-card", hidden: true });
  const line = (tag, textContent, className = "") => Object.assign(document.createElement(tag), { textContent, className });
  stage.append(card);
  return {
    get shown() { return !card.hidden; },
    hide: () => { card.hidden = true; },
    show: (heading, lines, does) => {
      card.replaceChildren(line("b", heading), ...lines.map((text) => line("p", text)), ...does ? [line("p", does, "does")] : []);
      card.hidden = false;
    },
    move: (x, y, { width, height }) => {
      const w = card.offsetWidth, h = card.offsetHeight;
      card.style.left = `${Math.max(6, Math.min(width - w - 6, x + 16 + w > width ? x - w - 14 : x + 16))}px`;
      card.style.top = `${Math.max(6, Math.min(height - h - 6, y + 14))}px`;
    },
  };
};
