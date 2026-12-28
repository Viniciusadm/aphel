(function () {
  __PHONE_MASK__
  var config = __APHEL_CONFIG__;
  var script = document.currentScript;
  var base = script && script.src ? new URL(script.src, window.location.href).origin : '';
  var styleId = 'aphel-lf-style';

  function element(tag, attributes, text) {
    var node = document.createElement(tag);
    Object.keys(attributes || {}).forEach(function (name) {
      node.setAttribute(name, attributes[name]);
    });
    if (text !== undefined && text !== null) node.textContent = text;
    return node;
  }

  function injectStyle() {
    if (document.getElementById(styleId)) return;
    var style = element('style', { id: styleId });
    style.textContent = config.style;
    document.head.appendChild(style);
  }

  function readJson(response) {
    return response.json().catch(function () { return {}; }).then(function (body) {
      return { ok: response.ok, body: body };
    });
  }

  function render(container, definition) {
    container.textContent = '';
    var look = definition.appearance || {};
    if ((' ' + container.className + ' ').indexOf(' aphel-lf ') < 0) container.className = (container.className + ' aphel-lf').trim();
    container.setAttribute('data-lf', definition.public_id);
    var hosted = container.classList.contains('site-form');
    if (!hosted) {
      Object.keys(look.attributes || {}).forEach(function (name) {
        container.setAttribute('data-' + name, look.attributes[name]);
      });
      Object.keys(look.vars || {}).forEach(function (name) {
        container.style.setProperty(name, look.vars[name]);
      });
    }
    if (look.logo_url || look.title || look.intro) {
      var head = element('div', { 'class': 'aphel-lf-head' });
      if (look.logo_url) head.appendChild(element('img', { 'class': 'aphel-lf-logo', src: base + look.logo_url, alt: '' }));
      if (look.title) head.appendChild(element('h2', { 'class': 'aphel-lf-title' }, look.title));
      if (look.intro) head.appendChild(element('p', { 'class': 'aphel-lf-intro' }, look.intro));
      container.appendChild(head);
    }
    var form = element('form', { 'class': 'aphel-lf-form', novalidate: 'novalidate' });
    var errors = {};
    var inputs = {};
    definition.fields.forEach(function (field) {
      var id = 'aphel-lf-' + definition.public_id + '-' + field.key;
      var wrapper = element('div', { 'class': 'aphel-lf-field' });
      var input;
      var marker = function (label) {
        if (!field.required) return;
        label.appendChild(element('span', { 'class': 'aphel-lf-req', 'aria-hidden': 'true' }, '*'));
      };
      if (field.kind === 'checkbox') {
        input = element('input', { type: 'checkbox', id: id, name: field.key, value: 'on' });
        var check = element('label', { 'for': id, 'class': 'aphel-lf-check' });
        check.appendChild(input);
        var checkText = element('span', {}, field.label);
        marker(checkText);
        check.appendChild(checkText);
        wrapper.appendChild(check);
      } else {
        var labelNode = element('label', { 'for': id }, field.label);
        marker(labelNode);
        wrapper.appendChild(labelNode);
        if (field.kind === 'textarea') {
          input = element('textarea', { id: id, name: field.key });
        } else if (field.kind === 'select') {
          input = element('select', { id: id, name: field.key });
          input.appendChild(element('option', { value: '' }, field.placeholder || 'Selecione'));
          field.options.forEach(function (option) {
            input.appendChild(element('option', { value: option.value }, option.label));
          });
        } else {
          var type = field.kind === 'email' ? 'email' : field.kind === 'phone' ? 'tel' : 'text';
          input = element('input', { type: type, id: id, name: field.key });
          if (field.kind === 'phone') maskPhone(input);
        }
        if (field.kind !== 'select') input.setAttribute('maxlength', String(field.max_length));
        if (field.placeholder && field.kind !== 'select') input.setAttribute('placeholder', field.placeholder);
        wrapper.appendChild(input);
      }
      if (field.required) input.setAttribute('required', 'required');
      var error = element('div', { 'class': 'aphel-lf-error', id: id + '-error', 'aria-live': 'polite' });
      wrapper.appendChild(error);
      errors[field.key] = error;
      inputs[field.key] = { field: field, input: input };
      form.appendChild(wrapper);
    });
    var trap = element('div', { 'class': 'aphel-lf-hp', 'aria-hidden': 'true' });
    var trapInput = element('input', { type: 'text', name: definition.honeypot_field, tabindex: '-1', autocomplete: 'off' });
    trap.appendChild(trapInput);
    form.appendChild(trap);
    var general = element('div', { 'class': 'aphel-lf-alert', role: 'alert' });
    form.appendChild(general);
    var button = element('button', { type: 'submit', 'class': 'aphel-lf-submit' }, definition.submit_label || 'Enviar');
    form.appendChild(button);

    form.addEventListener('submit', function (event) {
      event.preventDefault();
      general.textContent = '';
      Object.keys(errors).forEach(function (key) {
        errors[key].textContent = '';
        inputs[key].input.removeAttribute('aria-invalid');
      });
      var data = {};
      Object.keys(inputs).forEach(function (key) {
        var entry = inputs[key];
        data[key] = entry.field.kind === 'checkbox' ? entry.input.checked : entry.input.value;
      });
      data[definition.honeypot_field] = trapInput.value;
      button.setAttribute('aria-busy', 'true');
      fetch(base + definition.submit_path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(data)
      }).then(readJson).then(function (result) {
        if (result.ok) {
          var accepted = (result.body && result.body.data) || {};
          if (accepted.redirect_url) {
            window.location.href = accepted.redirect_url;
            return;
          }
          container.textContent = '';
          var done = element('div', { 'class': 'aphel-lf-success', role: 'status' });
          done.appendChild(element('span', { 'class': 'aphel-lf-success-icon', 'aria-hidden': 'true' }));
          done.appendChild(element('p', { 'class': 'aphel-lf-success-text' }, accepted.success_message || config.successMessage));
          container.appendChild(done);
          return;
        }
        var failure = (result.body && result.body.error) || {};
        var fields = (failure.details && failure.details.fields) || [];
        fields.forEach(function (violation) {
          if (errors[violation.field]) {
            errors[violation.field].textContent = violation.message;
            inputs[violation.field].input.setAttribute('aria-invalid', 'true');
          }
        });
        general.textContent = failure.message || config.failureMessage;
      }).catch(function () {
        general.textContent = config.failureMessage;
      }).then(function () {
        button.removeAttribute('aria-busy');
      });
    });
    container.appendChild(form);
  }

  function mount(container) {
    if (container.getAttribute('data-aphel-form-mounted')) return;
    container.setAttribute('data-aphel-form-mounted', 'true');
    fetch(base + config.definitionPath, { headers: { Accept: 'application/json' } })
      .then(function (response) {
        if (!response.ok) throw new Error('unavailable');
        return response.json();
      })
      .then(function (body) { render(container, body.data); })
      .catch(function () { container.textContent = config.unavailableMessage; });
  }

  function start() {
    injectStyle();
    var containers = document.querySelectorAll('[data-aphel-form]');
    Array.prototype.forEach.call(containers, function (container) {
      if (container.getAttribute('data-aphel-form') === config.publicId) mount(container);
    });
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
  else start();
})();
