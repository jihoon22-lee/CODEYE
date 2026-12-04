// Check file for the people pallet: it replaces the pallet's own test module in a work copy.
// Two people link accounts, one of them is suspended, and the reference count that linking
// took on each account is compared with what it was before.

use crate::{mock::*, pallet::Origin as PeopleOrigin, *};
use frame_support::assert_ok;
use indiv_pallet_members::RingMode;
use indiv_support::traits::RingExponent;

fn recognize(count: u8) -> Vec<PersonalId> {
	let mut ids = Vec::new();
	for i in 0..count {
		let id = PeoplePallet::reserve_new_id();
		let secret = MockCrypto::new_secret([i.wrapping_add(100); 32]);
		let public = MockCrypto::member_from_secret(&secret);
		PeoplePallet::recognize_personhood(id, Some(public)).unwrap();
		ids.push(id);
	}
	ids
}

#[test]
fn suspended_link_gives_back_its_account_reference() {
	TestExt::new().execute_with(|| {
		assert_ok!(Members::create_collection(
			0,
			PEOPLE_MEMBER_IDENTIFIER,
			1,
			RingMode::Flexible,
			RingExponent::R2e9,
			None,
		));
		let ids = recognize(4);
		Members::process_maintenance();

		let (kept, dropped) = (ids[1], ids[2]);
		let (kept_account, dropped_account) = (7001u64, 7002u64);
		let kept_start = frame_system::Account::<Test>::get(kept_account).sufficients;
		let dropped_start = frame_system::Account::<Test>::get(dropped_account).sufficients;

		assert_ok!(PeoplePallet::set_personal_id_account(
			RuntimeOrigin::from(PeopleOrigin::PersonalIdentity(kept)),
			kept_account,
			0
		));
		assert_ok!(PeoplePallet::set_personal_id_account(
			RuntimeOrigin::from(PeopleOrigin::PersonalIdentity(dropped)),
			dropped_account,
			0
		));

		assert_ok!(PeoplePallet::start_people_set_mutation_session());
		assert_ok!(PeoplePallet::suspend_personhood(&[dropped]));
		assert_ok!(PeoplePallet::end_people_set_mutation_session());

		let kept_now = frame_system::Account::<Test>::get(kept_account).sufficients;
		let dropped_now = frame_system::Account::<Test>::get(dropped_account).sufficients;
		println!("kept account: {} -> {}", kept_start, kept_now);
		println!("suspended account: {} -> {}", dropped_start, dropped_now);
		assert!(!pallet::AccountToPersonalId::<Test>::contains_key(dropped_account));
		assert_eq!(kept_now, kept_start + 1, "the linked account that stays keeps one reference");
		if dropped_now != dropped_start {
			panic!(
				"REFERENCE KEPT AFTER SUSPENSION: account still holds {} references, started with {}",
				dropped_now, dropped_start
			);
		}
	});
}
