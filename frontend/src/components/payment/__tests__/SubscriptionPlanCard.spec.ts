import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import { createPinia } from "pinia";
import { createI18n } from "vue-i18n";
import type { SubscriptionPlan } from "@/types/payment";
import SubscriptionPlanCard from "../SubscriptionPlanCard.vue";
import SubscriptionPlanDetails from "../SubscriptionPlanDetails.vue";

const i18n = createI18n({
  legacy: false,
  locale: "en",
  fallbackWarn: false,
  missingWarn: false,
  messages: {
    en: {
      payment: {
        days: "days",
        weeks: "weeks",
        months: "months",
        perMonth: "month",
        models: "Models",
        rechargeBenefits: {
          totalCredit: "Total credit",
          bonusBadge: "{percent}% bonus",
          extraBonus: "Extra credit",
        },
        subscriptionDesign: {
          planPrice: "Plan price",
          saveLabel: "You save",
          savePercent: "{percent}% off",
          originalPrice: "List price",
          standard: "Standard price",
        },
        planCard: {
          quota: "Quota",
          rate: "Rate",
          unlimited: "Unlimited",
          dailyLimit: "Daily limit",
          weeklyLimit: "Weekly limit",
          monthlyLimit: "Monthly limit",
          peakRate: "Peak rate",
        },
        subscribeNow: "Subscribe now",
      },
    },
  },
});

const mountPlanCard = (groupPlatform: string, overrides: Partial<SubscriptionPlan> = {}) =>
  mount(SubscriptionPlanCard, {
    props: {
      plan: {
        id: 1,
        group_id: 10,
        group_platform: groupPlatform,
        name: "Pro",
        price: 10,
        amount: 1000,
        features: [],
        rate_multiplier: 1,
        validity_days: 30,
        validity_unit: "day",
        supported_model_scopes: ["claude", "gemini_text", "gemini_image"],
        is_active: true,
        ...overrides,
      },
    },
    global: { plugins: [i18n, createPinia()] },
  });

describe("SubscriptionPlanCard", () => {
  it("does not show Antigravity model scopes for OpenAI plans", () => {
    const text = mountPlanCard("openai").text();

    expect(text).not.toContain("Claude");
    expect(text).not.toContain("Gemini");
    expect(text).not.toContain("Imagen");
  });

  it("shows model scopes for Antigravity plans", () => {
    const text = mountPlanCard("antigravity").text();

    expect(text).toContain("Claude");
    expect(text).toContain("Gemini");
    expect(text).toContain("Imagen");
  });

  // #4607：管理端保存的单位是复数（months/weeks），此前用户侧只匹配单数
  // 'month'，「1 个月」的套餐卡片被显示成「1天」。按上方测试消息渲染出的
  // 单位文案断言各分支。
  it("renders plural admin-form validity units instead of mislabeled days (#4607)", () => {
    expect(mountPlanCard("openai", { validity_days: 1, validity_unit: "months" }).get('.standard-offer').text()).toBe("month");
    expect(mountPlanCard("openai", { validity_days: 3, validity_unit: "months" }).get('.standard-offer').text()).toBe("3months");
    expect(mountPlanCard("openai", { validity_days: 2, validity_unit: "weeks" }).get('.standard-offer').text()).toBe("2weeks");
    expect(mountPlanCard("openai", { validity_days: 30, validity_unit: "day" }).get('.standard-offer').text()).toBe("30days");
  });

  it("uses the configured currency symbol while preserving USD for legacy plans", () => {
    const cnyPlan = mountPlanCard("openai", { currency: "CNY", original_price: 20 }).text();

    expect(cnyPlan).toContain("¥10");
    expect(cnyPlan).not.toContain("You save");
    expect(cnyPlan).not.toContain("50% off");
    expect(mountPlanCard("openai", { currency: "USD" }).text()).toContain("$10");
    expect(mountPlanCard("openai", { currency: "" }).text()).toContain("$10");
  });

  it.each([
    [100, 110, 10, 10],
    [200, 230, 30, 15],
    [500, 600, 100, 20],
  ])('shows %i paid, %i total credit and the declared bonus', (price, total, bonus, percent) => {
    const wrapper = mountPlanCard("openai", {
      price,
      currency: "CNY",
      original_price: 999,
      features: [`到账额度 ${total}（含赠送 ${bonus}）`],
    });
    expect(wrapper.get('[data-testid="plan-total-credit"]').text()).toBe(`$${total.toFixed(2)}`);
    expect(wrapper.get('[data-testid="plan-bonus"]').text()).toContain(`${percent}% bonus`);
    expect(wrapper.get('[data-testid="plan-bonus"]').text()).toContain(`+$${bonus.toFixed(2)}`);
    expect(wrapper.get('.amount-option-footer [data-testid="plan-bonus"]').exists()).toBe(true);
    expect(wrapper.get('.amount-option-footer .amount-check').exists()).toBe(true);
    expect(wrapper.element.lastElementChild?.classList.contains('amount-option-footer')).toBe(true);
    expect(wrapper.find('.plan-card-meta').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('OpenAI');
    expect(wrapper.text()).not.toContain('30days');
    expect(wrapper.find('s').exists()).toBe(false);
    expect(wrapper.text()).not.toContain("999");
  });

  it.each([0, 10, 9])("does not advertise savings when the list price is %i and the plan costs 10", (original_price) => {
    expect(mountPlanCard("openai", { original_price }).find('.standard-offer').exists()).toBe(true);
  });

  it.each([
    ["long Chinese", "企业全球加速专业订阅套餐（含高级模型与优先支持）"],
    ["long English", "Enterprise Global Acceleration Subscription with Priority Support"],
    ["unbroken token", "EnterpriseGlobalAccelerationSubscriptionWithPrioritySupport1234567890"],
  ])("keeps the full %s plan title accessible", (_label, name) => {
    const wrapper = mountPlanCard("openai", { name });
    const title = wrapper.get(".plan-title");

    expect(title.text()).toBe(name);
    expect(title.attributes("title")).toBe(name);

  });

  it("shows configured benefits and limits and emits selection without creating an order", async () => {
    const wrapper = mountPlanCard("openai", {
      description: "Includes advanced models and priority support.",
      group_name: "openai_订阅",
      rate_multiplier: 2.5,
      daily_limit_usd: 10,
      weekly_limit_usd: 50,
      monthly_limit_usd: 100,
      peak_rate_enabled: true,
      peak_rate_multiplier: 3,
      peak_start: "18:00",
      peak_end: "22:00",
    });

    expect(wrapper.text()).not.toContain("Includes advanced models and priority support.");
    expect(wrapper.attributes("title")).not.toContain("Includes advanced models and priority support.");
    expect(wrapper.text()).not.toContain("openai_订阅");
    const summary = mount(SubscriptionPlanDetails, { props: { plan: wrapper.props("plan") }, global: { plugins: [i18n, createPinia()] } });
    expect(summary.text()).not.toContain("openai_订阅");
    expect(summary.text()).not.toContain("Includes advanced models and priority support.");
    expect(summary.text()).not.toContain("Monthly limit");
    expect(summary.text()).not.toContain("$100.00");
    summary.unmount();
    expect(wrapper.text()).not.toContain("OpenAI");
    expect(wrapper.find('.plan-card-meta').exists()).toBe(false);
    expect(wrapper.get('[data-testid="plan-total-credit"]').text()).toBe("$100.00");
    expect(wrapper.get('.plan-card-details').text()).toContain("Daily limit$10.00");
    expect(wrapper.get('.plan-card-details').text()).toContain("Weekly limit$50.00");
    expect(wrapper.get('.plan-card-details').text()).not.toContain("Monthly limit");
    expect(wrapper.get('.plan-card-details').text()).not.toContain("$100.00");
    expect(wrapper.get('.plan-card-details').text()).toContain("Rate×2.5");
    expect(wrapper.get('.plan-card-details').text()).toContain("18:00-22:00 ×3");
    expect(wrapper.find('.sr-only').exists()).toBe(false);
    expect(wrapper.get("button").attributes("aria-label")).toContain("Subscribe now");
    await wrapper.get("button").trigger("click");
    expect(wrapper.emitted("select")?.[0]).toEqual([wrapper.props("plan")]);
  });

  it('keeps zero limits explicit and omits missing limits and duplicated credit declarations', () => {
    const wrapper = mountPlanCard('openai', { daily_limit_usd: 0, weekly_limit_usd: null, monthly_limit_usd: undefined, features: ['到账额度 110（含赠送 10）', '有效期 30 天', '支持全部模型', 'Priority support', 'Priority support'] });
    const details = wrapper.get('.plan-card-details');
    expect(details.text()).toContain('Daily limit$0.00');
    expect(details.text()).not.toContain('Weekly limit');
    expect(details.text()).not.toContain('Monthly limit');
    expect(details.text()).not.toContain('Unlimited');
    expect(details.text()).not.toContain('到账额度');
    expect(wrapper.text()).not.toContain('有效期 30 天');
    expect(wrapper.text()).not.toContain('支持全部模型');
    expect(wrapper.attributes('title')).not.toContain('有效期 30 天');
    expect(details.findAll('[role="listitem"]')).toHaveLength(1);
    expect(wrapper.find('.plan-card-meta').exists()).toBe(false);
    expect(wrapper.get('[data-testid="plan-bonus"]').text()).toContain('10%');
  });
});
