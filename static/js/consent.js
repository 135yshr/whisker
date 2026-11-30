// Google Consent Mode v2 for Google Tag Manager.
// Must be loaded as a blocking script BEFORE the Google Tag Manager snippet,
// so that the default (everything denied) is in the dataLayer first.
(function () {
  'use strict';

  var STORAGE_KEY = 'whisker_consent';

  var GRANTED = {
    ad_storage: 'granted',
    ad_user_data: 'granted',
    ad_personalization: 'granted',
    analytics_storage: 'granted'
  };

  var DENIED = {
    ad_storage: 'denied',
    ad_user_data: 'denied',
    ad_personalization: 'denied',
    analytics_storage: 'denied'
  };

  window.dataLayer = window.dataLayer || [];
  function gtag() { dataLayer.push(arguments); }
  window.gtag = gtag;

  gtag('consent', 'default', {
    ad_storage: 'denied',
    ad_user_data: 'denied',
    ad_personalization: 'denied',
    analytics_storage: 'denied',
    wait_for_update: 500
  });

  // With Do Not Track on, consent stays denied: no stored choice is applied
  // and the visitor is never asked.
  var dnt = navigator.doNotTrack === '1' || window.doNotTrack === '1';
  if (dnt) return;

  var stored = null;
  try { stored = localStorage.getItem(STORAGE_KEY); } catch (e) { /* ignore */ }
  if (stored === 'granted') {
    // The update reaches GTM before or with its first tags.
    gtag('consent', 'update', GRANTED);
  }

  // Store a choice and tell Consent Mode, together.
  function choose(value) {
    try { localStorage.setItem(STORAGE_KEY, value); } catch (e) { /* ignore */ }
    gtag('consent', 'update', value === 'granted' ? GRANTED : DENIED);
  }

  function banner() { return document.getElementById('whisker-consent-banner'); }

  function openBanner() {
    var b = banner();
    if (!b) return;
    b.hidden = false;
    var accept = document.getElementById('whisker-consent-accept');
    if (accept) accept.focus();
  }

  function wire() {
    var b = banner();
    var accept = document.getElementById('whisker-consent-accept');
    var reject = document.getElementById('whisker-consent-reject');
    if (b && accept && reject) {
      accept.addEventListener('click', function () { choose('granted'); b.hidden = true; });
      reject.addEventListener('click', function () { choose('denied'); b.hidden = true; });
    }
    // "Cookie settings" in the footer reopens the choice on every page, so it
    // can be withdrawn as easily as it was given.
    var settings = document.getElementById('whisker-consent-settings');
    if (settings) {
      settings.hidden = false;
      settings.addEventListener('click', openBanner);
    }
    // Ask only when there is no choice yet.
    if (stored === null && b) {
      b.hidden = false;
    }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', wire);
  } else {
    wire();
  }
})();
