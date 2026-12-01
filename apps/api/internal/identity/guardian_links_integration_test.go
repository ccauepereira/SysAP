package identity

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMinorGuardianLinksSerializeConcurrentClosures(t *testing.T) {
	databaseURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SYSAP_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	owner := createLoginFixture(t, admin, ctx, "owner", "active", "active", false)
	athleteID := uuid.New()
	guardianIDs := []uuid.UUID{uuid.New(), uuid.New()}
	linkIDs := []uuid.UUID{uuid.New(), uuid.New()}
	organizationID := owner.organizationID
	fortaleza, err := time.LoadLocation("America/Fortaleza")
	if err != nil {
		t.Fatal(err)
	}
	localNow := time.Now().In(fortaleza)
	today := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, fortaleza)
	birthDate := today.AddDate(-14, 0, 0)
	fixtureTx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fixtureTx.Rollback(ctx) }()
	if _, err = fixtureTx.Exec(ctx, `set constraints all deferred`); err != nil {
		t.Fatal(err)
	}
	_, err = fixtureTx.Exec(ctx, `insert into app.profiles(id,full_name) values($1,'Atleta menor sintético'),($2,'Responsável sintético 1'),($3,'Responsável sintético 2')`, athleteID, guardianIDs[0], guardianIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fixtureTx.Exec(ctx, `insert into app.athlete_profiles(id,organization_id,enrollment_number,display_name,phone_e164,email,status,birth_date) values($1,$2,$3,'Atleta menor sintético','+15555550199','minor@example.test','activated',$4)`, athleteID, organizationID, numericIdentifier(), birthDate); err != nil {
		t.Fatal(err)
	}
	for i := range guardianIDs {
		if _, err = fixtureTx.Exec(ctx, `insert into app.guardian_profiles(organization_id,profile_id,access_identifier,email) values($1,$2,$3,$4)`, organizationID, guardianIDs[i], numericIdentifier(), fmt.Sprintf("guardian-%s@example.test", guardianIDs[i].String())); err != nil {
			t.Fatal(err)
		}
		if _, err = fixtureTx.Exec(ctx, `insert into app.guardian_athlete_links(id,organization_id,guardian_profile_id,athlete_profile_id,relationship_label,authorized_by_profile_id) select $1,$2,gp.id,$3,'responsável', $4 from app.guardian_profiles gp where gp.profile_id=$5 and gp.organization_id=$2`, linkIDs[i], organizationID, athleteID, owner.profileID, guardianIDs[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixtureTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		tx, beginErr := admin.Begin(ctx)
		if beginErr != nil {
			t.Errorf("fixture cleanup could not begin: %v", beginErr)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, e := tx.Exec(ctx, `set local session_replication_role=replica`); e != nil {
			t.Errorf("fixture cleanup setup failed: %v", e)
			return
		}
		for _, q := range []string{
			`delete from app.guardian_athlete_links where athlete_profile_id=$1`,
			`delete from app.athlete_profiles where id=$1`,
			`delete from app.guardian_profiles where profile_id=any($1::uuid[])`,
			`delete from app.profiles where id=any($1::uuid[])`,
		} {
			args := []any{athleteID}
			if q == `delete from app.guardian_profiles where profile_id=any($1::uuid[])` || q == `delete from app.profiles where id=any($1::uuid[])` {
				args = []any{append([]uuid.UUID{athleteID}, guardianIDs...)}
			}
			if _, e := tx.Exec(ctx, q, args...); e != nil {
				t.Errorf("fixture cleanup failed: %v", e)
				return
			}
		}
		if e := tx.Commit(ctx); e != nil {
			t.Errorf("fixture cleanup commit failed: %v", e)
		}
		owner.remove(t, admin, ctx)
	}()

	// The SQL age calculation must match the API on the day before and the
	// civil anniversary. The first remains a minor; the second is 15.
	var sqlBefore, sqlOn bool
	if err := admin.QueryRow(ctx, `select pg_catalog.age($1::timestamp,$2::timestamp)<interval '15 years', pg_catalog.age($1::timestamp,$3::timestamp)<interval '15 years'`, today, today.AddDate(-15, 0, 1), today.AddDate(-15, 0, 0)).Scan(&sqlBefore, &sqlOn); err != nil {
		t.Fatal(err)
	}
	if !sqlBefore || sqlOn {
		t.Fatalf("SQL age boundary before=%v on=%v; expected true,false", sqlBefore, sqlOn)
	}
	if !isUnderFifteen(today.AddDate(-15, 0, 1), today) || isUnderFifteen(today.AddDate(-15, 0, 0), today) {
		t.Fatal("API civil birthday boundary diverged from expected rule")
	}

	first, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := admin.Begin(ctx)
	if err != nil {
		_ = first.Rollback(ctx)
		t.Fatal(err)
	}
	for i, tx := range []pgx.Tx{first, second} {
		if _, err := tx.Exec(ctx, `update app.guardian_athlete_links set status='closed',closed_at=now(),closed_by_profile_id=$2 where id=$1 and status='active'`, linkIDs[i], owner.profileID); err != nil {
			_ = first.Rollback(ctx)
			_ = second.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := first.Commit(ctx); err != nil {
		_ = second.Rollback(ctx)
		t.Fatalf("first closure should leave one active guardian: %v", err)
	}
	err = second.Commit(ctx)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("second concurrent closure error=%v; want SQLSTATE 23514", err)
	}
	var active int
	if err := admin.QueryRow(ctx, `select count(*) from app.guardian_athlete_links where athlete_profile_id=$1 and status='active'`, athleteID).Scan(&active); err != nil || active != 1 {
		t.Fatalf("active guardian links=%d err=%v; want 1", active, err)
	}
}

func numericIdentifier() string {
	id := uuid.New()
	value := new(big.Int).SetBytes(id[:])
	value.Mod(value, big.NewInt(10_000_000_000))
	return fmt.Sprintf("%010d", value.Int64())
}
