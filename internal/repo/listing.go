package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/maidulcu/masaar-crm/internal/domain"
	"github.com/maidulcu/masaar-crm/internal/tenant"
)

// ErrListingNotFound is returned when a listing does not exist in the caller's company. It wraps
// pgx.ErrNoRows so handlers answer 404.
var ErrListingNotFound = fmt.Errorf("listing not found: %w", pgx.ErrNoRows)

type ListingRepo struct {
	db *pgxpool.Pool
}

func NewListingRepo(db *pgxpool.Pool) *ListingRepo {
	return &ListingRepo{db: db}
}

func (r *ListingRepo) List(ctx context.Context, companyID uuid.UUID, page, limit int) (*domain.PaginatedResult[domain.Listing], error) {
	offset := (page - 1) * limit

	var total int
	if err := r.db.QueryRow(ctx, `SELECT COUNT(*) FROM listings WHERE company_id = $1`, companyID).Scan(&total); err != nil {
		return nil, fmt.Errorf("count listings: %w", err)
	}

	rows, err := r.db.Query(ctx, listQuery, companyID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list listings: %w", err)
	}
	defer rows.Close()

	listings, err := scanListings(rows)
	if err != nil {
		return nil, err
	}

	return &domain.PaginatedResult[domain.Listing]{
		Data:  listings,
		Total: total,
		Page:  page,
		Limit: limit,
	}, nil
}

// GetByID returns a listing in the caller's company. (It previously reused listQuery with
// mismatched arguments and failed on every call.)
func (r *ListingRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.Listing, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	return r.getOne(ctx, listSelect+` WHERE l.id = $1 AND l.company_id = $2`, id, cid)
}

// GetPublicByID returns a PUBLISHED listing regardless of company, for the unauthenticated
// share page where the listing id is the credential. Unpublished listings, and listings of a
// suspended company, are never returned.
func (r *ListingRepo) GetPublicByID(ctx context.Context, id uuid.UUID) (*domain.Listing, error) {
	return r.getOne(ctx, listSelect+` WHERE l.id = $1 AND l.status = $2
		AND EXISTS (SELECT 1 FROM companies co WHERE co.id = l.company_id AND co.is_active)`, id, domain.ListingStatusPublished)
}

func (r *ListingRepo) getOne(ctx context.Context, q string, args ...any) (*domain.Listing, error) {
	rows, err := r.db.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("get listing: %w", err)
	}
	defer rows.Close()

	listings, err := scanListings(rows)
	if err != nil {
		return nil, err
	}
	if len(listings) == 0 {
		return nil, fmt.Errorf("listing not found")
	}
	return &listings[0], nil
}

func (r *ListingRepo) Create(ctx context.Context, l *domain.Listing) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	l.CompanyID = cid // never trust a company id supplied by the client
	if err := r.assertAgent(ctx, cid, l.AssignedTo); err != nil {
		return err
	}
	l.ID = uuid.New()
	if l.PortalSyncStatus == nil {
		// The column is NOT NULL; a nil map would be written as NULL and fail every create
		// that did not send portal_sync_status (the web form never does).
		l.PortalSyncStatus = map[string]interface{}{}
	}
	var publishedAt *time.Time // a listing created already published is stamped like a later publish
	if l.Status == domain.ListingStatusPublished {
		now := time.Now()
		publishedAt = &now
		l.PublishedAt = publishedAt
	}
	_, err = r.db.Exec(ctx, `
		INSERT INTO listings (
			id, company_id, title, description, property_type, listing_type,
			price, currency, rent_period,
			area, community, subcommunity, city, emirate, latitude, longitude,
			bedrooms, bathrooms, total_sqft, plot_sqft, parking_spaces, furnishing, amenities, year_built,
			cover_image_url, image_urls, virtual_tour_url, video_url,
			status, featured, reference_number, available_from,
			assigned_to, owner_name, owner_phone, owner_email,
			portal_sync_status, created_by, updated_by,
			permit_number, permit_expiry, permit_qr_url, published_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,
			$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,
			$33,$34,$35,$36,$37,$38,$39,$40,$41,$42,$43
		)
	`, l.ID, l.CompanyID, l.Title, l.Description, l.PropertyType, l.ListingType,
		l.Price, l.Currency, l.RentPeriod,
		l.Area, l.Community, l.Subcommunity, l.City, l.Emirate, l.Latitude, l.Longitude,
		l.Bedrooms, l.Bathrooms, l.TotalSqft, l.PlotSqft, l.ParkingSpaces, l.Furnishing, l.Amenities, l.YearBuilt,
		l.CoverImageURL, l.ImageURLs, l.VirtualTourURL, l.VideoURL,
		l.Status, l.Featured, l.ReferenceNumber, l.AvailableFrom,
		l.AssignedTo, l.OwnerName, l.OwnerPhone, l.OwnerEmail,
		l.PortalSyncStatus, l.CreatedBy, l.UpdatedBy,
		l.PermitNumber, l.PermitExpiry, l.PermitQRURL, publishedAt,
	)
	return err
}

func (r *ListingRepo) Update(ctx context.Context, l *domain.Listing) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	if err := r.assertAgent(ctx, cid, l.AssignedTo); err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE listings SET
			title=$1, description=$2, property_type=$3, listing_type=$4,
			price=$5, currency=$6, rent_period=$7,
			area=$8, community=$9, subcommunity=$10, city=$11, emirate=$12, latitude=$13, longitude=$14,
			bedrooms=$15, bathrooms=$16, total_sqft=$17, plot_sqft=$18, parking_spaces=$19, furnishing=$20, amenities=$21, year_built=$22,
			cover_image_url=$23, image_urls=$24, virtual_tour_url=$25, video_url=$26,
			status=$27, featured=$28, reference_number=$29, available_from=$30,
			assigned_to=$31, owner_name=$32, owner_phone=$33, owner_email=$34,
			updated_by=$35, updated_at=NOW(),
			permit_number=$38, permit_expiry=$39, permit_qr_url=$40
		WHERE id=$36 AND company_id=$37
	`, l.Title, l.Description, l.PropertyType, l.ListingType,
		l.Price, l.Currency, l.RentPeriod,
		l.Area, l.Community, l.Subcommunity, l.City, l.Emirate, l.Latitude, l.Longitude,
		l.Bedrooms, l.Bathrooms, l.TotalSqft, l.PlotSqft, l.ParkingSpaces, l.Furnishing, l.Amenities, l.YearBuilt,
		l.CoverImageURL, l.ImageURLs, l.VirtualTourURL, l.VideoURL,
		l.Status, l.Featured, l.ReferenceNumber, l.AvailableFrom,
		l.AssignedTo, l.OwnerName, l.OwnerPhone, l.OwnerEmail,
		l.UpdatedBy, l.ID, cid,
		l.PermitNumber, l.PermitExpiry, l.PermitQRURL,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrListingNotFound
	}
	return nil
}

// UpdateStatus sets the listing status. Publishing stamps published_at the first time (it was
// never set anywhere). A missing or foreign listing is ErrListingNotFound.
func (r *ListingRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status domain.ListingStatus) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE listings SET status = $1,
		       published_at = CASE WHEN $4::boolean THEN COALESCE(published_at, NOW()) ELSE published_at END,
		       updated_at = NOW()
		WHERE id = $2 AND company_id = $3`, string(status), id, cid, status == domain.ListingStatusPublished)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrListingNotFound
	}
	return nil
}

// OfferCount is how many offers hang off the listing: they are ON DELETE CASCADE, so deleting the
// listing deletes them.
func (r *ListingRepo) OfferCount(ctx context.Context, id uuid.UUID) (int, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	err = r.db.QueryRow(ctx, `SELECT COUNT(*) FROM offers WHERE listing_id = $1 AND company_id = $2`, id, cid).Scan(&n)
	return n, err
}

// SetPermitOverride lets an admin advertise a listing whose permit is missing or expired
// (reason required), or clears the override when userID is nil.
func (r *ListingRepo) SetPermitOverride(ctx context.Context, id uuid.UUID, userID *uuid.UUID, reason string) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE listings SET permit_override_by = $1,
		       permit_override_at = CASE WHEN $1::uuid IS NULL THEN NULL ELSE NOW() END,
		       permit_override_reason = $2, updated_at = NOW()
		 WHERE id = $3 AND company_id = $4`, userID, reason, id, cid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (r *ListingRepo) Delete(ctx context.Context, id uuid.UUID) error {
	cid, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `DELETE FROM listings WHERE id=$1 AND company_id=$2`, id, cid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrListingNotFound
	}
	return nil
}

// assertAgent verifies an optional assignee is an active admin/agent of the company.
func (r *ListingRepo) assertAgent(ctx context.Context, cid uuid.UUID, assignedTo *uuid.UUID) error {
	if assignedTo == nil {
		return nil
	}
	var ok bool
	if err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND company_id = $2 AND is_active AND role IN ('admin','agent'))`, *assignedTo, cid).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrForeignReference
	}
	return nil
}

// listSelect is the shared column list; listQuery/getQuery add their own predicates.
const listSelect = `
	SELECT l.id, l.company_id,
	       l.title, COALESCE(l.description, ''), l.property_type, l.listing_type,
	       l.price, COALESCE(l.currency, 'AED'), l.rent_period,
	       COALESCE(l.area, ''), COALESCE(l.community, ''), COALESCE(l.subcommunity, ''), COALESCE(l.city, ''), COALESCE(l.emirate, ''), l.latitude, l.longitude,
	       COALESCE(l.bedrooms, 0), COALESCE(l.bathrooms, 0), COALESCE(l.total_sqft, 0), COALESCE(l.plot_sqft, 0), COALESCE(l.parking_spaces, 0), l.furnishing, l.amenities, l.year_built,
	       COALESCE(l.cover_image_url, ''), l.image_urls, COALESCE(l.virtual_tour_url, ''), COALESCE(l.video_url, ''),
	       l.status, l.featured, COALESCE(l.reference_number, ''), l.available_from,
	       l.assigned_to, COALESCE(l.owner_name, ''), COALESCE(l.owner_phone, ''), COALESCE(l.owner_email, ''),
	       l.portal_sync_status,
	       l.permit_number, l.permit_expiry, l.permit_qr_url,
	       l.permit_override_by, l.permit_override_at, l.permit_override_reason,
	       COALESCE((SELECT s.country FROM company_settings s WHERE s.company_id = l.company_id), 'AE'),
	       l.published_at, l.created_at, l.updated_at, l.created_by, l.updated_by
	FROM listings l
`

const listQuery = listSelect + `
	WHERE l.company_id = $1
	ORDER BY l.featured DESC, l.created_at DESC
	LIMIT $2 OFFSET $3
`

func scanListings(rows pgx.Rows) ([]domain.Listing, error) {
	var listings []domain.Listing
	for rows.Next() {
		var l domain.Listing
		if err := rows.Scan(
			&l.ID, &l.CompanyID,
			&l.Title, &l.Description, &l.PropertyType, &l.ListingType,
			&l.Price, &l.Currency, &l.RentPeriod,
			&l.Area, &l.Community, &l.Subcommunity, &l.City, &l.Emirate, &l.Latitude, &l.Longitude,
			&l.Bedrooms, &l.Bathrooms, &l.TotalSqft, &l.PlotSqft, &l.ParkingSpaces, &l.Furnishing, &l.Amenities, &l.YearBuilt,
			&l.CoverImageURL, &l.ImageURLs, &l.VirtualTourURL, &l.VideoURL,
			&l.Status, &l.Featured, &l.ReferenceNumber, &l.AvailableFrom,
			&l.AssignedTo, &l.OwnerName, &l.OwnerPhone, &l.OwnerEmail,
			&l.PortalSyncStatus,
			&l.PermitNumber, &l.PermitExpiry, &l.PermitQRURL,
			&l.PermitOverrideBy, &l.PermitOverrideAt, &l.PermitOverrideReason,
			&l.Country,
			&l.PublishedAt, &l.CreatedAt, &l.UpdatedAt, &l.CreatedBy, &l.UpdatedBy,
		); err != nil {
			return nil, fmt.Errorf("scan listing: %w", err)
		}
		listings = append(listings, l)
	}
	return listings, nil
}

// ListPublished returns the company's published listings (up to 5,000), newest first,
// for the portal feed.
func (r *ListingRepo) ListPublished(ctx context.Context) ([]domain.Listing, error) {
	cid, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, listSelect+` WHERE l.company_id = $1 AND l.status = 'published'
		ORDER BY l.updated_at DESC LIMIT 5000`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanListings(rows)
}
