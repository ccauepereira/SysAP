import Link from "next/link";
import { Card } from "@/features/product/product-ui";

export type BirthdayItem = { athlete_id: string; name: string; date: string };

export function BirthdayList({ items }: { items: BirthdayItem[] | null }) {
  return <div className="product-page">
    <header className="product-header"><h1>Aniversariantes</h1><p>Hoje e nos próximos 30 dias, conforme o calendário de Fortaleza.</p></header>
    <Link className="product-button product-button-secondary" href="/atletas">Voltar para Atletas</Link>
    <Card>{items === null ? <p role="alert">Não foi possível consultar os aniversariantes. Confirme sua identidade em duas etapas e tente novamente.</p> : items.length === 0 ? <p>Nenhum aniversariante nos próximos 30 dias.</p> : <ul>{items.map((item) => <li key={`${item.athlete_id}-${item.date}`}><strong>{item.name}</strong> · {item.date.split("-").reverse().join("/")}</li>)}</ul>}</Card>
  </div>;
}
