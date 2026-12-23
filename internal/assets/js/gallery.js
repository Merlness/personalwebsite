// The photo viewer of a collection. Each photo is a plain link to its large
// copy, so the page works without this script. With it, the link opens the
// viewer: arrow keys and buttons move, Escape closes, and the keyboard returns
// to the photo that was on screen last.
(function () {
  var viewer = document.getElementById('viewer');
  var links = Array.prototype.slice.call(document.querySelectorAll('#gallery .shot'));
  if (!viewer || !viewer.showModal || !links.length) return;
  var img = document.getElementById('viewer-img');
  var text = document.getElementById('viewer-text');
  var story = document.getElementById('viewer-story');
  var at = 0, opened = 0;

  function show(i) {
    at = (i + links.length) % links.length;
    var link = links[at], thumb = link.querySelector('img');
    img.src = link.href;
    img.alt = thumb.alt;
    text.textContent = (link.dataset.caption ? link.dataset.caption + ' · ' : '') + (at + 1) + ' of ' + links.length;
    story.hidden = !link.dataset.story;
    if (link.dataset.story) story.href = link.dataset.story;
    new Image().src = links[(at + 1) % links.length].href;
  }

  // The picture leaves empty space around it. A click there closes the viewer,
  // a click on the photo itself does not.
  function onPhoto(e) {
    if (!img.naturalWidth) return true; // still loading
    var box = img.getBoundingClientRect(), pad = parseFloat(getComputedStyle(img).paddingLeft), padY = parseFloat(getComputedStyle(img).paddingTop);
    var w = box.width - 2 * pad, h = box.height - 2 * padY;
    var k = Math.min(w / img.naturalWidth, h / img.naturalHeight);
    return Math.abs(e.clientX - box.left - box.width / 2) < img.naturalWidth * k / 2 &&
      Math.abs(e.clientY - box.top - box.height / 2) < img.naturalHeight * k / 2;
  }

  links.forEach(function (link, i) {
    link.addEventListener('click', function (e) {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button) return;
      e.preventDefault();
      show(i);
      viewer.showModal();
      viewer.focus(); // on the viewer itself, so a second Enter does nothing
      opened = Date.now();
    });
  });
  viewer.addEventListener('click', function (e) {
    if (Date.now() - opened < 500) return; // the second half of a double click
    var button = e.target.closest('button');
    if (button && button.dataset.step) return show(at + Number(button.dataset.step));
    if (button || e.target === viewer || (e.target === img && !onPhoto(e))) viewer.close();
  });
  viewer.addEventListener('keydown', function (e) {
    if (e.key === 'ArrowRight') show(at + 1);
    else if (e.key === 'ArrowLeft') show(at - 1);
  });
  viewer.addEventListener('close', function () {
    img.removeAttribute('src');
    links[at].focus();
  });
})();
