// Zero-framework 56x56 click-through agent pointer surface.
const img = document.createElement("img");
img.src = "/branding/agent-pointer.svg";
img.alt = "";
img.className = "agent-pointer";
document.body.append(img);

void fetch("/branding/agent-pointer.json")
  .then((r) => r.json())
  .then((meta: {width?: number; height?: number}) => {
    if (meta.width) img.style.width = `${meta.width}px`;
    if (meta.height) img.style.height = `${meta.height}px`;
  })
  .catch(() => {
    /* SVG default dimensions apply */
  });
