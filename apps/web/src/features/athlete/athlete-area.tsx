import Image from "next/image";
import Link from "next/link";
import { CalendarDays, ClipboardCheck, Home, Megaphone, ReceiptText, UserRound, UsersRound } from "lucide-react";
import { LogoutButton } from "@/features/auth/logout-button";
import type { Athlete, AthleteCharge, AthleteGeneralNotice, AthleteSession, AthleteTrainingNotice } from "./athlete-data";
import { AthleteAgenda } from "./athlete-agenda";
import { AttendanceAthlete } from "@/features/attendance/attendance-athlete";
import "./athlete.css";

const sections = ["inicio", "turma", "agenda", "frequencia", "mensalidades", "avisos", "perfil"] as const;
type Section = (typeof sections)[number];
export function isAthleteSection(value: string): value is Section {
  return sections.some((section) => section === value);
}
const navigation = [
  { section: "inicio", label: "Início", icon: Home, mobile: true },
  { section: "turma", label: "Minha turma", icon: UsersRound, mobile: false },
  { section: "agenda", label: "Agenda", icon: CalendarDays, mobile: true },
  { section: "frequencia", label: "Frequência", icon: ClipboardCheck, mobile: false },
  { section: "mensalidades", label: "Mensalidades", icon: ReceiptText, mobile: false },
  { section: "avisos", label: "Avisos", icon: Megaphone, mobile: true },
  { section: "perfil", label: "Perfil", icon: UserRound, mobile: true },
] as const;
function href(section: Section) { return section === "inicio" ? "/atleta" : `/atleta/${section}`; }

function Navigation({ current, mobile = false }: { current: Section; mobile?: boolean }) {
  return <nav aria-label={mobile ? "Navegação principal do atleta" : "Seções da área do atleta"} className={mobile ? "athlete-bottom" : "athlete-sidebar-nav"}>
    {navigation.filter((item) => !mobile || item.mobile).map(({ section, label, icon: Icon }) =>
      <Link key={section} href={href(section)} aria-current={current === section ? "page" : mobile && section === "inicio" && (current === "turma" || current === "frequencia" || current === "mensalidades") ? "location" : undefined}>
        <Icon size={20} aria-hidden="true" /><span>{label}</span>
      </Link>)}
  </nav>;
}

function Unavailable({ title, children }: { title: string; children: string }) {
  return <section className="athlete-notice"><h2>{title}</h2><p>{children}</p></section>;
}

const weekdayLabels = ["Domingo", "Segunda-feira", "Terça-feira", "Quarta-feira", "Quinta-feira", "Sexta-feira", "Sábado"];
function formatSessionDate(value: string) { const parts = value.split("-"); const year = Number(parts[0] ?? 0); const month = Number(parts[1] ?? 1); const day = Number(parts[2] ?? 1); return new Intl.DateTimeFormat("pt-BR", { dateStyle: "full", timeZone: "UTC" }).format(new Date(Date.UTC(year, month - 1, day, 12))); }
function formatCents(value: number) { const cents = BigInt(value); return `R$ ${new Intl.NumberFormat("pt-BR").format(cents / 100n)},${String(cents % 100n).padStart(2, "0")}`; }
function shortDate(value: string) { return value.split("-").reverse().join("/"); }
function SessionStatus({ status }: { status: AthleteSession["status"] }) { const text = status === "cancelled" ? "Cancelado" : status === "changed" ? "Alterado" : "Confirmado"; return <span className={`athlete-session-status athlete-session-${status}`}>{text}</span>; }
export function selectNextAthleteSession(sessions: readonly AthleteSession[], now = new Date()): AthleteSession | undefined {
  const localParts = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Fortaleza", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" }).formatToParts(now);
  const values = Object.fromEntries(localParts.filter((part) => part.type !== "literal").map(({ type, value }) => [type, value]));
  const localNow = `${values.year}-${values.month}-${values.day}T${values.hour}:${values.minute}:${values.second}`;
  return sessions.filter((session) => session.status !== "cancelled" && `${session.date}T${session.startsAt}:00` > localNow).sort((a, b) => `${a.date}T${a.startsAt}`.localeCompare(`${b.date}T${b.startsAt}`))[0];
}

function Content({ section, athlete }: { section: Section; athlete: Athlete }) {
  const group = athlete.groups.length ? athlete.groups.join(", ") : "Nenhuma turma ativa vinculada.";
  const upcoming = selectNextAthleteSession(athlete.sessions);
  if (section === "inicio") return <>
    <p className="athlete-eyebrow">ÁREA DO ATLETA</p><h1>Olá, {athlete.name.split(" ")[0]}.</h1><p className="athlete-muted">{group}</p>
    {athlete.birthdayToday && <section className="athlete-notice"><h2>Feliz aniversário!</h2><p>A equipe da Artur Performance deseja um ótimo dia para você.</p></section>}
    <div className="athlete-heading"><h2>Seu próximo treino</h2><Link href="/atleta/agenda">Ver agenda</Link></div>
    {athlete.sessionsStatus === "error" ? <Unavailable title="Agenda temporariamente indisponível">Não foi possível consultar os treinos. Atualize a página para tentar novamente.</Unavailable> : upcoming ? <SessionCard session={upcoming} /> : <Unavailable title="Nenhum treino previsto">Ainda não há treino futuro previsto para sua turma. Procure a administração se precisar de orientação.</Unavailable>}
    <div className="athlete-heading"><h2>Avisos da academia</h2><Link href="/atleta/avisos">Ver avisos</Link></div>
    <AthleteNotices athlete={athlete} compact />
    <div className="athlete-heading"><h2>Mensalidades</h2><Link href="/atleta/mensalidades">Ver histórico</Link></div>
    {athlete.chargesStatus === "error" ? <Unavailable title="Mensalidades temporariamente indisponíveis">Não foi possível consultar suas cobranças. Tente novamente mais tarde.</Unavailable> : (() => { const open = athlete.charges.filter((charge) => charge.status !== "paid").sort((a, b) => a.dueDate.localeCompare(b.dueDate))[0]; return open ? <ChargeCard charge={open} /> : <Unavailable title="Nenhuma cobrança em aberto">Consulte o histórico para ver cobranças registradas.</Unavailable>; })()}
    <div className="athlete-heading"><h2>Sua rotina, em dia</h2></div>
    <div className="athlete-shortcuts">{navigation.filter(({ section: item }) => item === "turma" || item === "frequencia" || item === "mensalidades").map(({ section: item, icon: Icon, label }) => <Link href={href(item)} key={item}><Icon aria-hidden="true" size={22} /><span>{label}</span></Link>)}</div>
    <Link className="athlete-row-link" href="/atleta/evaluations">Consultar avaliação individual <span aria-hidden="true">→</span></Link>
    <p className="athlete-help">Precisa de ajuda? A administração pode orientar você sobre sua rotina na academia.</p>
  </>;
  if (section === "turma") return <><p className="athlete-eyebrow">ÁREA DO ATLETA</p><h1>Minha turma</h1><p className="athlete-muted">Seu ponto de encontro com o futebol.</p>{athlete.trainingGroups.length ? athlete.trainingGroups.map((item) => <section className="athlete-card" key={item.id}><h2>{item.name}</h2><p>{item.location || "Local ainda não informado."}</p>{item.schedule.length ? <dl className="athlete-details">{item.schedule.map((slot) => <div key={slot.weekday}><dt>{weekdayLabels[slot.weekday]}</dt><dd>{slot.startsAt}–{slot.endsAt}</dd></div>)}</dl> : <p>Rotina semanal ainda não cadastrada.</p>}</section>) : <Unavailable title="Sua turma ainda não está aqui">Não há turma ativa vinculada ao seu cadastro. Procure a administração para verificar.</Unavailable>}<Link className="athlete-row-link" href="/atleta/agenda">Consultar agenda <span aria-hidden="true">→</span></Link></>;
  if (section === "agenda") return <><p className="athlete-eyebrow">ÁREA DO ATLETA</p><h1>Agenda</h1><p className="athlete-muted">Consulte as ocorrências da sua turma. Você não pode alterá-las.</p><AthleteAgenda initialSessions={athlete.sessions} initialStatus={athlete.sessionsStatus} /></>;
  if (section === "frequencia") return <><p className="athlete-eyebrow">ÁREA DO ATLETA</p><h1>Frequência</h1><p className="athlete-muted">Consulte somente seus registros de presença.</p><AttendanceAthlete /></>;
  if (section === "perfil") return <><p className="athlete-eyebrow">ÁREA DO ATLETA</p><h1>Perfil</h1><p className="athlete-muted">Seu cadastro e os acessos da sua rotina.</p><h2>Dados de cadastro</h2><dl className="athlete-details"><div><dt>Nome completo</dt><dd>{athlete.name}</dd></div><div><dt>Matrícula</dt><dd>{athlete.enrollment}</dd></div><div><dt>Turma</dt><dd>{group}</dd></div></dl><h2>Sua rotina</h2>{navigation.filter(({ section: item }) => item === "turma" || item === "frequencia" || item === "mensalidades").map(({ section: item, label }) => <Link className="athlete-row-link" href={href(item)} key={item}>{label}<span aria-hidden="true">→</span></Link>)}<h2>Conta e ajuda</h2><Link className="athlete-row-link" href="/recuperar-acesso">Recuperar acesso <span aria-hidden="true">→</span></Link><div className="athlete-logout"><LogoutButton /></div></>;
  const messages = {
    agenda: ["Agenda", "Confira os encontros da sua turma.", "Agenda ainda indisponível", "Os treinos ainda não estão disponíveis nesta área. Procure a administração para consultar horários e locais."],
    frequencia: ["Frequência", "Consulte seus registros de presença.", "Frequência ainda indisponível", "Os registros de presença ainda não estão disponíveis nesta área."],
    mensalidades: ["Mensalidades", "Consulte as cobranças disponibilizadas para você.", "Mensalidades ainda indisponíveis", "As informações financeiras ainda não estão disponíveis nesta área. O pagamento é registrado pela administração."],
    avisos: ["Avisos", "Alterações e cancelamentos de treinos da sua turma.", "Nenhum aviso recente", "Quando houver uma alteração ou cancelamento, a informação aparecerá aqui."],
  } as const;
  const [title, description, notice, detail] = messages[section];
  if (section === "avisos") return <><p className="athlete-eyebrow">ÁREA DO ATLETA</p><h1>{title}</h1><p className="athlete-muted">Comunicados internos e alterações dos seus treinos.</p><AthleteNotices athlete={athlete} /></>;
  if (section === "mensalidades") return <><p className="athlete-eyebrow">ÁREA DO ATLETA</p><h1>Mensalidades</h1><p className="athlete-muted">Consulte suas cobranças. O pagamento é registrado manualmente pela administração; não há pagamento pelo aplicativo.</p>{athlete.chargesStatus === "error" ? <Unavailable title="Mensalidades temporariamente indisponíveis">Não foi possível consultar suas cobranças. Atualize a página para tentar novamente.</Unavailable> : athlete.charges.length ? <div className="athlete-notice-list">{athlete.charges.map((charge) => <ChargeCard key={charge.id} charge={charge} />)}</div> : <Unavailable title="Nenhuma mensalidade registrada">Quando a administração registrar uma cobrança autorizada, ela aparecerá aqui.</Unavailable>}</>;
  return <><p className="athlete-eyebrow">ÁREA DO ATLETA</p><h1>{title}</h1><p className="athlete-muted">{description}</p><Unavailable title={notice}>{detail}</Unavailable></>;
}

function SessionCard({ session }: { session: AthleteSession }) { return <article className="athlete-card athlete-session-card"><div className="athlete-session-head"><strong>{formatSessionDate(session.date)}</strong><SessionStatus status={session.status} /></div><h2>{session.startsAt}–{session.endsAt}</h2><p>{session.groupName}</p><p>{session.location || "Local não informado"}</p>{session.extraordinary && <p>Treino extraordinário</p>}{session.reason && <p className="athlete-session-reason">{session.reason}</p>}</article>; }

function NoticeCard({ notice }: { notice: AthleteTrainingNotice }) { return <article className="athlete-notice athlete-training-notice"><div className="athlete-session-head"><strong>{notice.status === "cancelled" ? "Treino cancelado" : "Treino alterado"}</strong><span>{formatSessionDate(notice.date)}</span></div><p><strong>{notice.groupName}</strong> · {notice.startsAt}–{notice.endsAt}</p><p>{notice.location || "Local não informado"}</p>{notice.reason && <p>{notice.reason}</p>}<p className="athlete-notice-footnote">Aviso dentro do SysAP. Nenhuma mensagem externa foi enviada.</p></article>; }

function GeneralNoticeCard({ notice }: { notice: AthleteGeneralNotice }) { return <article className="athlete-notice"><strong>{notice.title}</strong><p>{notice.body}</p></article>; }

function ChargeCard({ charge }: { charge: AthleteCharge }) {
  const status = charge.status === "paid" ? "Paga" : charge.status === "overdue" ? "Atrasada" : "Pendente";
  return <article className="athlete-card"><div className="athlete-session-head"><strong>Competência {charge.competence.split("-").reverse().join("/")}</strong><span>{status}</span></div><h2>{formatCents(charge.amountCents)}</h2><p>Vencimento: {shortDate(charge.dueDate)}</p>{charge.paidOn && <p>Pagamento registrado em {shortDate(charge.paidOn)} pela administração.</p>}</article>;
}

function AthleteNotices({ athlete, compact = false }: { athlete: Athlete; compact?: boolean }) {
  const general = compact ? athlete.generalNotices.slice(0, 3) : athlete.generalNotices;
  const training = compact ? athlete.notices.slice(0, 3) : athlete.notices;
  const empty = athlete.generalNoticesStatus === "ready" && athlete.noticesStatus === "ready" && !general.length && !training.length;
  return <div className="athlete-notice-list">
    {athlete.generalNoticesStatus === "error" && <Unavailable title="Comunicados temporariamente indisponíveis">Não foi possível consultar os comunicados. Atualize a página para tentar novamente.</Unavailable>}
    {general.map((notice) => <GeneralNoticeCard key={notice.id} notice={notice} />)}
    {athlete.noticesStatus === "error" && <Unavailable title="Avisos de treino temporariamente indisponíveis">Não foi possível consultar as alterações de treino. Atualize a página para tentar novamente.</Unavailable>}
    {training.map((notice) => <NoticeCard key={notice.id} notice={notice} />)}
    {empty && <Unavailable title="Nenhum aviso recente">Quando houver comunicados ou alterações de treino, eles aparecerão aqui.</Unavailable>}
  </div>;
}

export function AthleteArea({ section, athlete }: { section: Section; athlete: Athlete | null }) {
  return <div className="athlete-area"><a className="skip-link" href="#athlete-content">Pular para o conteúdo</a><aside className="athlete-sidebar"><Brand /><p className="athlete-eyebrow">ÁREA DO ATLETA</p><Navigation current={section} /></aside><div className="athlete-main"><header className="athlete-mobile-brand"><Brand /></header><main id="athlete-content" className="athlete-content">{athlete ? <Content section={section} athlete={athlete} /> : <><h1>Não foi possível carregar seus dados</h1><p role="alert">Tente atualizar a página ou procure a administração. Nenhuma informação foi alterada.</p><Link href={href(section)}>Tentar novamente</Link><div className="athlete-logout"><LogoutButton /></div></>}</main></div><Navigation current={section} mobile /></div>;
}

function Brand() {
  return <div className="athlete-brand"><Image src="/brand/artur-performance-logo.png" alt="Artur Performance" width={64} height={64} priority /><div><strong>SysAP</strong><span>Artur Performance</span></div></div>;
}
