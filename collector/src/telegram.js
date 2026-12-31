// Messages to the owner. Without TELEGRAM_TOKEN and TELEGRAM_CHAT nothing is sent.

const TIME_LIMIT_MS = 5000;

/** The short number of a panel, the same as on its own page. */
export const shortId = (id) => id.slice(0, 8).toUpperCase();

export function crashText({ id, model, fw, crash, crashes }) {
  const lines = [`Кубик ${shortId(id)} (${model}, ${fw}): сбой программы`,
    `Сбоев с прошлого отчёта: ${crashes}`];
  if (crash) lines.push(`Причина ${crash.reason}, работал ${crash.up} с, адрес ${crash.at ?? "не известен"}`);
  return lines.join("\n");
}

export const silenceText = (panels) =>
  `Больше суток нет отчётов: ${panels.map((p) => shortId(p.id)).join(", ")}`;

/** Send a message. A failure is only counted as such: the report is already stored. */
export async function tell(env, text) {
  if (!env.TELEGRAM_TOKEN || !env.TELEGRAM_CHAT) return false;
  const server = env.TELEGRAM_SERVER ?? "https://api.telegram.org";
  try {
    const answer = await fetch(`${server}/bot${env.TELEGRAM_TOKEN}/sendMessage`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ chat_id: env.TELEGRAM_CHAT, text }),
      signal: AbortSignal.timeout(TIME_LIMIT_MS),
    });
    return answer.ok;
  } catch {
    return false;
  }
}
