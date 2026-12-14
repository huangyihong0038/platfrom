(function () {
  "use strict";

  const paths = {
    brand: "M12 2.5 20 7v10l-8 4.5L4 17V7l8-4.5Z M4 7l8 4.5L20 7 M12 11.5v10 M8 4.75l8 4.5v4.5",
    grid: "M4 4h6v6H4z M14 4h6v6h-6z M4 14h6v6H4z M14 14h6v6h-6z",
    clock: "M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z M12 7v5l3 2",
    file: "M6 3h8l4 4v14H6z M14 3v5h4 M9 12h6 M9 16h6",
    plus: "M12 5v14 M5 12h14",
    message: "M5 5h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-7l-5 4v-4H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2Z M8 10h8 M8 13h5",
    layers: "M12 3 3 8l9 5 9-5-9-5Z M3 12l9 5 9-5 M3 16l9 5 9-5",
    shield: "M12 3 4.5 6v5c0 4.5 3 8 7.5 10 4.5-2 7.5-5.5 7.5-10V6L12 3Z M9 12l2 2 4-4",
    sparkle: "M12 3c.8 5.2 3.8 8.2 9 9-5.2.8-8.2 3.8-9 9-.8-5.2-3.8-8.2-9-9 5.2-.8 8.2-3.8 9-9Z",
    users: "M15 8a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z M5 20v-2a4 4 0 0 1 4-4h6a4 4 0 0 1 4 4v2 M17.5 5a3 3 0 0 1 0 6 M20 14.5a3.8 3.8 0 0 1 2 3.5v1 M6.5 5a3 3 0 0 0 0 6 M4 14.5A3.8 3.8 0 0 0 2 18v1",
    sliders: "M4 7h16 M4 17h16 M8 4v6 M16 14v6",
    chevron: "m9 5 7 7-7 7",
    down: "m6 9 6 6 6-6",
    check: "m5 12 4 4L19 6",
    close: "m6 6 12 12 M18 6 6 18",
    download: "M12 3v12 M7 10l5 5 5-5 M4 16v5h16v-5",
    menu: "M4 6h16 M4 12h16 M4 18h16",
    hash: "M10 3 7 21 M17 3l-3 18 M4 9h16 M3 15h16",
    calendar: "M4 5h16v15H4z M8 3v4 M16 3v4 M4 10h16",
    list: "M9 6h11 M9 12h11 M9 18h11 M4 6h.2 M4 12h.2 M4 18h.2",
    book: "M12 6c-3-2-6-2-9-1v14c3-1 6-1 9 1 3-2 6-2 9-1V5c-3-1-6-1-9 1Zm0 0v14",
  };

  window.drawIcons = function (container) {
    for (const canvas of container.querySelectorAll("canvas[data-icon]")) {
      const context = canvas.getContext("2d");
      context.scale(2, 2);
      context.strokeStyle = getComputedStyle(canvas).color;
      context.lineWidth = 1.65;
      context.lineJoin = "round";
      context.lineCap = "round";
      context.stroke(new Path2D(paths[canvas.dataset.icon]));
    }
  };

  function drawOrbit(context, radiusX, radiusY, angle, strength) {
    context.beginPath();
    context.ellipse(344, 115, radiusX, radiusY, angle, 0, Math.PI * 2);
    context.strokeStyle = "rgba(173, 151, 255, " + strength + ")";
    context.lineWidth = 1;
    context.stroke();
  }

  function drawNode(context, x, y, color, radius) {
    context.save();
    context.shadowBlur = radius * 4;
    context.shadowColor = color;
    context.fillStyle = color;
    context.beginPath();
    context.arc(x, y, radius, 0, Math.PI * 2);
    context.fill();
    context.restore();
  }

  function polygon(context, points, fill, border) {
    context.beginPath();
    context.moveTo(...points[0]);
    for (const point of points.slice(1)) context.lineTo(...point);
    context.closePath();
    context.fillStyle = fill;
    context.fill();
    context.strokeStyle = border;
    context.lineWidth = 1;
    context.stroke();
  }

  function drawGrid(context) {
    context.save();
    context.translate(344, 160);
    context.transform(1, 0.21, -0.8, 0.21, 0, 0);
    context.strokeStyle = "rgba(160, 140, 255, .12)";
    context.lineWidth = 1;
    for (let offset = -210; offset <= 210; offset += 23) {
      context.beginPath();
      context.moveTo(-230, offset);
      context.lineTo(230, offset);
      context.moveTo(offset, -230);
      context.lineTo(offset, 230);
      context.stroke();
    }
    context.restore();
  }

  window.drawHero = function (canvas) {
    if (!canvas) return;
    const context = canvas.getContext("2d");
    context.scale(2, 2);
    const aura = context.createRadialGradient(349, 115, 9, 349, 115, 175);
    aura.addColorStop(0, "rgba(136, 86, 255, .33)");
    aura.addColorStop(0.49, "rgba(103, 60, 226, .15)");
    aura.addColorStop(1, "rgba(103, 60, 226, 0)");
    context.fillStyle = aura;
    context.fillRect(0, 0, 590, 232);
    drawGrid(context);
    drawOrbit(context, 203, 51, -0.21, 0.19);
    drawOrbit(context, 168, 43, -0.21, 0.32);
    drawOrbit(context, 135, 34, 0.27, 0.27);
    drawOrbit(context, 220, 67, 0.17, 0.12);

    polygon(context, [[344, 122], [406, 150], [344, 179], [282, 150]], "rgba(147, 112, 255, .1)", "rgba(167, 142, 255, .38)");
    polygon(context, [[344, 93], [401, 119], [344, 145], [287, 119]], "rgba(116, 80, 242, .22)", "rgba(177, 152, 255, .62)");
    polygon(context, [[287, 85], [344, 111], [344, 133], [287, 107]], "#5941ae", "#a58af4");
    polygon(context, [[344, 111], [401, 85], [401, 107], [344, 133]], "#3b2b78", "#9778ee");
    const surface = context.createLinearGradient(310, 58, 382, 116);
    surface.addColorStop(0, "#c8b7ff");
    surface.addColorStop(0.52, "#9b7bff");
    surface.addColorStop(1, "#6745dd");
    context.save();
    context.shadowColor = "rgba(173, 132, 255, .72)";
    context.shadowBlur = 25;
    polygon(context, [[344, 59], [401, 85], [344, 111], [287, 85]], surface, "#d2bfff");
    context.restore();
    polygon(context, [[344, 73], [369, 85], [344, 96], [319, 85]], "rgba(45, 24, 101, .35)", "rgba(239, 226, 255, .72)");
    drawNode(context, 344, 85, "#fcf3ff", 3);
    drawNode(context, 180, 130, "#a584ff", 3);
    drawNode(context, 226, 145, "#ceb5ff", 3.5);
    drawNode(context, 461, 151, "#b78fff", 3.7);
    drawNode(context, 492, 74, "#d2b9ff", 3.4);
    drawNode(context, 520, 80, "#9c80f9", 2);
    drawNode(context, 279, 53, "#e3d5ff", 1.8);
    drawNode(context, 414, 44, "#b4a0f9", 1.5);
    drawNode(context, 396, 175, "#b4a0f9", 1.7);
    drawNode(context, 265, 183, "#9c80f9", 1.3);
  };
})();
