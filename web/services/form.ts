type ValidatedControl = HTMLElement & {
  validity?: ValidityState;
  validationMessage?: string;
  labels?: NodeListOf<HTMLLabelElement> | null;
  label?: string;
  type?: string;
  min?: string;
  max?: string;
  step?: string;
  minLength?: number;
  maxLength?: number;
};

const utf8Encoder = new TextEncoder();
export const utf8Length = (value: string) => utf8Encoder.encode(value).length;

/** 与后台保持相同长度限制，兼容已有的中文账号。 */
export function usernameValidation(value: string, noWhitespace = false): string | null {
  const username = value.trim();
  const length = utf8Length(username);
  if (length < 3) return '用户名太短，请增加字符。';
  if (length > 20) return '用户名太长，请缩短后再试。';
  if (noWhitespace && /[\r\n\t ]/.test(username)) return '用户名不能包含空白字符。';
  return null;
}

export function loginPasswordValidation(value: string): string | null {
  const length = utf8Length(value);
  if (length < 6) return '密码太短，请补全后再试。';
  return length > 72 ? '密码太长，请缩短后再试。' : null;
}

/** 新密码要求至少 8 个字符，登录仍兼容已有的较短密码。 */
export function teamPasswordValidation(value: string): string | null {
  if (Array.from(value).length < 8) return '密码至少需要 8 个字符。';
  return utf8Length(value) > 72 ? '密码太长，请缩短后再试。' : null;
}

function fieldLabel(control: ValidatedControl): string {
  const labels = Array.from(control.labels ?? []).map((label) => label.textContent?.trim()).filter(Boolean);
  if (labels.length) return labels.join(' ');
  const root = control.getRootNode() as Document | ShadowRoot;
  const external = control.id ? Array.from(root.querySelectorAll<HTMLLabelElement>('label')).find((label) => label.htmlFor === control.id)?.textContent?.trim() : '';
  return external || control.closest('label')?.textContent?.trim() || control.label?.trim()
    || control.getAttribute('aria-label') || control.getAttribute('label') || '此项';
}

function validationText(control: ValidatedControl): string {
  const label = fieldLabel(control);
  const validity = control.validity;
  const type = control.type || control.localName;
  const date = type === 'date' || type === 'sp-date-picker';
  if (!validity) return `${label}填写不正确，请检查。`;
  if (validity.valueMissing) {
    const choose = ['select-one', 'select-multiple', 'select', 'checkbox', 'radio', 'file', 'sp-select', 'sp-date-picker'].includes(type);
    return `${choose ? '请选择' : '请填写'}${label}。`;
  }
  if (validity.badInput) return date ? `${label}格式不正确，请选择有效日期。` : `请输入有效的${label}。`;
  if (validity.typeMismatch) {
    if (type === 'email') return `${label}格式不正确，请输入有效的邮箱地址。`;
    if (type === 'url') return `${label}格式不正确，请输入完整的网址。`;
    return `${label}格式不正确。`;
  }
  if (validity.rangeUnderflow) return `${label}不能${date ? '早于' : '小于'} ${control.min || control.getAttribute('min') || '最小值'}。`;
  if (validity.rangeOverflow) return `${label}不能${date ? '晚于' : '大于'} ${control.max || control.getAttribute('max') || '最大值'}。`;
  if (validity.stepMismatch) return `${label}请按 ${control.step || control.getAttribute('step') || '指定'} 的间隔填写。`;
  if (validity.tooShort) return `${label}至少需要 ${control.minLength ?? control.getAttribute('minlength')} 个字符。`;
  if (validity.tooLong) return `${label}最多允许 ${control.maxLength ?? control.getAttribute('maxlength')} 个字符。`;
  if (validity.patternMismatch) return `${label}格式不正确。`;
  if (validity.customError && control.validationMessage) return control.validationMessage;
  return `${label}填写不正确，请检查。`;
}

/** 通过原生表单约束检查，在页面显示错误并聚焦对应字段。 */
export function validateForm(form: HTMLFormElement): string | null {
  if (form.checkValidity()) return null;
  const invalid = Array.from(form.elements).find((control) => control.matches(':invalid') && control.localName !== 'fieldset')
    ?? Array.from(form.querySelectorAll<HTMLElement>(':invalid')).find((control) => control.localName !== 'fieldset');
  if (!(invalid instanceof HTMLElement)) return '请检查表单内容。';
  invalid.focus();
  return validationText(invalid as ValidatedControl);
}
